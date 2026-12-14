package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/tunservice"
)

func (a *appRuntime) registerTun(mux *http.ServeMux) {
	mux.HandleFunc("/api/tun/status", a.handleTunStatus)
	mux.HandleFunc("/api/tun/service/install", a.handleTunInstall)
	mux.HandleFunc("/api/tun/service/uninstall", a.handleTunUninstall)
	mux.HandleFunc("/api/tun/set", a.handleTunSet)
}

func (a *appRuntime) handleTunStatus(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeUserErr(rw, errors.New("请使用 GET"))
		return
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) tunStatus() map[string]any {
	settings, _ := configstore.LoadCoreSettings()
	installed, running := false, false
	if a != nil && a.coreDir != "" {
		installed, running = tunservice.Probe(a.coreDir)
	} else if a != nil && a.tunReady != nil {
		installed = a.tunReady()
		running = installed
	}
	mode := "process"
	if runtime.GOOS == "linux" {
		mode = "setcap"
	} else if runtime.GOOS == "darwin" {
		mode = "launchd"
	} else if runtime.GOOS == "windows" {
		mode = "service"
	}
	stack := settings.TunStack
	if stack == "" {
		stack = "mixed"
	}
	msg := "免 TUN 精准模式"
	active := settings.TunEnabled && a != nil && a.core != nil && a.core.Status().Running && (running || runtime.GOOS == "linux")
	if active {
		msg = "TUN 全协议接管"
	} else if settings.TunEnabled {
		msg = "TUN 尚未运行"
	}
	needs := settings.TunEnabled && !installed
	return map[string]any{
		"ok":               true,
		"enabled":          settings.TunEnabled,
		"active":           active,
		"stack":            stack,
		"mode":             mode,
		"serviceInstalled": installed,
		"serviceRunning":   running,
		"needsInstall":     needs,
		"message":          msg,
	}
}

func (a *appRuntime) handleTunInstall(rw http.ResponseWriter, r *http.Request) {
	if a == nil || a.installTun == nil {
		writeUserErr(rw, core.ErrTunServiceNotReady)
		return
	}
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if err := a.installTun(); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) handleTunUninstall(rw http.ResponseWriter, r *http.Request) {
	if err := a.changeTun(r.Context(), false, "", true); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) notifyTunSync(reason string) {
	if a == nil {
		return
	}
	a.invalidateTrayState()
	if a.hub != nil {
		snap := a.snapshot()
		a.hub.broadcast(sseEvent{
			Type:       "sync",
			Reason:     reason,
			ShouldDiag: true,
			Snapshot:   &snap,
		})
	}
}

func (a *appRuntime) handleTunSet(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool   `json:"enabled"`
		Stack   string `json:"stack"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	if err := a.applyTun(r.Context(), req.Enabled, req.Stack); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) applyTun(ctx context.Context, enabled bool, stack string) error {
	return a.changeTun(ctx, enabled, stack, false)
}

// Restore the user's proxies before taking the old listeners offline.
// An uninstalled service cannot be used as a rollback target.
func (a *appRuntime) changeTun(ctx context.Context, enabled bool, stack string, uninstall bool) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	old, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	if uninstall && a.uninstallTun == nil {
		return core.ErrTunServiceNotReady
	}
	if enabled && (a.tunReady == nil || !a.tunReady()) {
		return core.ErrTunServiceNotReady
	}
	restart := a.core != nil && a.core.Status().Running && (!uninstall || old.TunEnabled)
	if restart {
		if err := a.stopRuntimeLocked(); err != nil {
			return err
		}
	}
	if uninstall {
		if err := a.uninstallTun(); err != nil {
			if restart {
				return errors.Join(err, a.restartTunCore(ctx))
			}
			return err
		}
	}
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.TunEnabled = enabled
		if stack != "" {
			s.TunStack = stack
		}
		return nil
	}); err != nil {
		if restart && !uninstall {
			return errors.Join(err, a.restartTunCore(ctx))
		}
		return err
	}
	if !restart {
		return nil
	}
	if err := a.restartTunCore(ctx); err != nil {
		if uninstall {
			return errors.New("TUN 服务已卸载，但内核重启失败，" + publicErr(err))
		}
		rollbackErr := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
			s.TunEnabled = old.TunEnabled
			s.TunStack = old.TunStack
			return nil
		})
		if rollbackErr == nil && !errors.Is(err, context.Canceled) {
			rollbackErr = a.restartTunCore(ctx)
		}
		if rollbackErr != nil {
			return errors.New("TUN 切换失败，原配置恢复失败，" + publicErr(rollbackErr))
		}
		return err
	}
	reason := "已切换为免 TUN 精准模式"
	if enabled {
		reason = "TUN 全协议接管已开启"
	}
	a.notifyTunSync(reason)
	return nil
}

func (a *appRuntime) restartTunCore(ctx context.Context) error {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	startCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	_, _, err = a.startCore(startCtx, settings)
	if err != nil {
		a.broadcastCore("error", "内核重启失败，"+publicErr(err), 0, 0)
	}
	return err
}
