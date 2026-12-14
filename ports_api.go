package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

func (a *appRuntime) handleCorePorts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(w, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Mixed      int `json:"mixedPort"`
		Controller int `json:"controllerPort"`
		AI         int `json:"aiDedicatedPort"`
		Speed      int `json:"speedTestPort"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeUserErr(w, err)
		return
	}
	ports := core.Ports{Mixed: req.Mixed, Controller: req.Controller, AIDedicated: req.AI, SpeedTest: req.Speed}
	if err := a.changePorts(r.Context(), ports); err != nil {
		writeUserErr(w, err)
		return
	}
	a.handleCoreStatus(w, r)
}

func setPorts(s *configstore.CoreSettings, p core.Ports) {
	s.MixedPort, s.ControllerPort = p.Mixed, p.Controller
	s.AIDedicatedPort, s.SpeedTestPort = p.AIDedicated, p.SpeedTest
	s.FixedPorts = true
}

func (a *appRuntime) changePorts(ctx context.Context, p core.Ports) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	st := a.core.Status()
	current := core.Ports{}
	if st.Running {
		current = st.Ports
	}
	if err := p.CheckAvailable(current); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !st.Running || p == current {
		return configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error { setPorts(s, p); return nil })
	}
	old, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	// Keep the last working listeners even if the preceding start used
	// automatic port allocation. Do not change the browser UI's own port.
	fixed := old.FixedPorts
	setPorts(&old, current)
	old.FixedPorts = fixed
	next := old
	setPorts(&next, p)
	// Once the old listeners go offline finish the transition even if the
	// browser closes. A deliberate Stop can still cancel the running start.
	restart := func(settings configstore.CoreSettings) error {
		run, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		// The TUN helper can acknowledge Stop just before the OS releases
		// its sockets. Do not let those listeners force a port remap.
		if old.TunEnabled {
			target := core.Ports{Mixed: settings.MixedPort, Controller: settings.ControllerPort, AIDedicated: settings.AIDedicatedPort, SpeedTest: settings.SpeedTestPort}
			deadline := time.Now().Add(2 * time.Second)
			for target.CheckAvailable(core.Ports{}) != nil && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
		}
		_, warning, err := a.startCore(run, settings)
		if err != nil {
			return err
		}
		if warning != "" {
			return errors.New(warning)
		}
		return nil
	}
	err = a.stopRuntimeLocked()
	if err == nil {
		err = restart(next)
	}
	if err == nil {
		return nil
	}
	reason := publicErr(err)
	if a.core.Status().Running {
		if stopErr := a.stopRuntimeLocked(); stopErr != nil {
			reason += "，" + publicErr(stopErr)
		}
	}
	// Restore the file even if restarting the previous core also fails.
	saveErr := configstore.SaveCoreSettings(old)
	restartErr := restart(old)
	if failure := errors.Join(saveErr, restartErr); failure != nil {
		msg := fmt.Sprintf("端口修改失败（%s），恢复原配置时出错（%s）", reason, publicErr(failure))
		a.broadcastCore("error", msg, 0, 0)
		return errors.New(msg)
	}
	return fmt.Errorf("端口修改失败，已恢复原配置（%s）", reason)
}
