package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/configurator"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/diagnostics"
	"proxy-box/internal/platform"
	"proxy-box/internal/speedtest"
	"proxy-box/internal/sysproxy"
	"proxy-box/internal/tunservice"
)

type coreController interface {
	Start(ctx context.Context, binaryPath string, params core.ConfigParams, providers []core.ProviderSpec) (core.Status, error)
	Stop() error
	Reload(ctx context.Context, params core.ConfigParams, providers []core.ProviderSpec) error
	SwitchMode(ctx context.Context, mode string) error
	Status() core.Status
}

type coreEvent struct {
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded,omitempty"`
	Total      int64  `json:"total,omitempty"`
	Message    string `json:"message,omitempty"`
}

// Locking:
//
// mu guards cancelStart and the speed runner pointer.
// shutdownMu guards system-proxy enable/restore and Shutdown's restore-then-stop section.
// opMu guards core configuration: mode switches, reloads, subscription list edits, and app switches that reload the core.
//
// lifecycleMu serializes starts, stops and TUN transitions. Cancel before waiting for it.
// Lock order: lifecycleMu, opMu, shutdownMu. mu is independent.
// Binary download, subscription download, controller network checks, and delay tests run outside opMu.
// reloadLive is the one load-settings, copy-live-mode, Reload sequence. Callers hold opMu.

type appRuntime struct {
	hub          *sseHub
	core         coreController
	speed        *speedtest.Runner
	coreDir      string
	restore      func() error
	restoreApps  func() error
	setProxy     func(host string, port int, bypass string) error
	ensureBinary func(ctx context.Context, coreDir string, proxyURLs []string, onProgress core.ProgressFunc) (string, error)
	importBinary func(srcPath, coreDir string) (string, error)
	proxyURLs    func() []string
	detect       func() detector.SystemSnapshot
	runDiag      func(clientName, proxyHost string, proxyPort int) diagnostics.DiagnosticReport

	mu                    sync.Mutex
	cancelStart           context.CancelFunc
	lifecycleMu           sync.Mutex
	proxyActive           atomic.Bool
	dailyPicker, aiPicker channelPicker
	routingEpoch          atomic.Uint64
	shutdownMu            sync.Mutex
	opMu                  sync.Mutex

	geoOnce      sync.Once
	geo          *geoCtl
	downloadGeo  func(context.Context, string, string, core.ProgressFunc) error
	preflightGeo func(context.Context, string, string, string) error
	flight       *subFlight
	trayState    trayStateCache
	tunReady     func() bool
	installTun   func() error
	uninstallTun func() error
}

func newAppRuntime(hub *sseHub) (*appRuntime, error) {
	dir, err := platform.CoreDir()
	if err != nil {
		return nil, fmt.Errorf("无法创建内核目录: %w", err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("无法解析内核目录: %w", err)
	}
	mgr := core.NewManager(dir)
	a := &appRuntime{
		hub:     hub,
		core:    mgr,
		coreDir: dir,
		restore: sysproxy.Restore,
		restoreApps: func() error {
			_, err := configurator.RestoreAll()
			return err
		},
		setProxy:     sysproxy.Set,
		ensureBinary: core.EnsureBinary,
		importBinary: core.ImportBinary,
		flight:       newSubFlight(),
	}
	bindCoreExit(a)
	wireTun(a, mgr)
	return a, nil
}

func wireTun(a *appRuntime, mgr *core.Manager) {
	mgr.SetTunController(coreDirTun{dir: a.coreDir})
	a.tunReady = func() bool { return tunservice.Ready(a.coreDir) }
	a.installTun = func() error { return tunservice.Install(a.coreDir) }
	a.uninstallTun = func() error { return tunservice.Uninstall(a.coreDir) }
}

type coreDirTun struct {
	dir string
}

func (c coreDirTun) Start(ctx context.Context, binaryPath, coreDir string, ownerPID int) error {
	client, err := tunservice.Open(c.dir)
	if err != nil {
		return core.ErrTunServiceNotReady
	}
	if err := client.Start(ctx, binaryPath, coreDir, ownerPID); err != nil {
		return core.ErrTunServiceNotReady
	}
	return nil
}

func (c coreDirTun) Running(ctx context.Context) (bool, error) {
	client, err := tunservice.Open(c.dir)
	if err != nil {
		return false, err
	}
	return client.Running(ctx)
}

func (c coreDirTun) Stop(ctx context.Context) error {
	client, err := tunservice.Open(c.dir)
	if err != nil {
		return core.ErrTunServiceNotReady
	}
	return client.Stop(ctx)
}

// handleCoreExit runs after mihomo exits by itself. A deliberate Stop does not call it.
func (a *appRuntime) handleCoreExit() {
	if a == nil {
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	err := a.restoreLocked()
	err = errors.Join(err, configstore.UpdateCoreSettings(func(settings *configstore.CoreSettings) error {
		settings.SystemProxy = false
		return nil
	}))
	msg := "内核意外退出，已还原系统代理"
	if err != nil {
		msg = "内核意外退出，代理设置未能完全还原，请检查系统和应用代理"
	}
	a.broadcastCore("error", msg, 0, 0)
	a.invalidateTrayState()
}

// Caller holds shutdownMu. Attempt both restores even if one fails.
func (a *appRuntime) restoreLocked() error {
	var err error
	if a.restore != nil {
		err = a.restore()
	}
	if err == nil {
		a.proxyActive.Store(false)
	}
	if a.restoreApps != nil {
		err = errors.Join(err, a.restoreApps())
	}
	return err
}

func bindCoreExit(a *appRuntime) {
	if a == nil || a.core == nil {
		return
	}
	hook, ok := a.core.(interface{ SetExitHook(func()) })
	if !ok {
		return
	}
	hook.SetExitHook(func() {
		a.lifecycleMu.Lock()
		defer a.lifecycleMu.Unlock()
		// An old exit callback may have queued behind a successful restart.
		if !a.core.Status().Running {
			a.handleCoreExit()
		}
	})
}

// Shutdown preserves the startup preference when quitting the application.
func (a *appRuntime) Shutdown() {
	if a != nil {
		_ = a.stopCore(false)
	}
}

func (a *appRuntime) stopCore(disable bool) error {
	a.mu.Lock()
	if a.cancelStart != nil {
		a.cancelStart()
	}
	a.mu.Unlock()
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	err := a.stopRuntimeLocked()
	if disable {
		err = errors.Join(err, configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
			s.Enabled = false
			return nil
		}))
		a.broadcastCore("stopped", "内核已停止", 0, 0)
	}
	return err
}

// Caller holds lifecycleMu. TUN transitions also use this restore-before-stop sequence.
func (a *appRuntime) stopRuntimeLocked() error {
	a.mu.Lock()
	speed := a.speed
	a.mu.Unlock()
	if speed != nil {
		speed.Stop()
	}
	a.cancelGeo()
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	err := a.restoreLocked()
	if a.core != nil {
		err = errors.Join(err, a.core.Stop())
	}
	a.invalidateTrayState()
	return err
}

func (a *appRuntime) bootCore() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, _, err := a.StartEnabled(ctx); err != nil && !errors.Is(err, context.Canceled) {
		a.broadcastCore("error", startFailure(err), 0, 0)
	}
}

func (a *appRuntime) StartEnabled(ctx context.Context) (core.Status, string, error) {
	return a.startConfigured(ctx, false)
}

func (a *appRuntime) startConfigured(ctx context.Context, force bool) (core.Status, string, error) {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return core.Status{}, "", err
	}
	if !force && !settings.Enabled {
		return core.Status{}, "", nil
	}
	if st := a.core.Status(); st.Running {
		return st, "", nil
	}
	return a.startCore(ctx, settings)
}

// Caller holds lifecycleMu. opMu stays available during downloads and startup.
func (a *appRuntime) startCore(ctx context.Context, settings configstore.CoreSettings) (core.Status, string, error) {
	runCtx, cancel := a.replaceStart(ctx)
	defer cancel()

	a.broadcastCore("download", "正在准备内核", 0, 0)
	path, err := a.ensureBinary(runCtx, a.coreDir, a.candidateProxies(), func(downloaded, total int64) {
		a.broadcastCore("download", "正在下载内核", downloaded, total)
	})
	if err != nil {
		return core.Status{}, "", err
	}
	if err := runCtx.Err(); err != nil {
		return core.Status{}, "", err
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return core.Status{}, "", err
	}
	if err := runCtx.Err(); err != nil {
		return core.Status{}, "", err
	}
	st, err := a.core.Start(runCtx, path, a.coreParams(settings), providerSpecs(subs))
	if err != nil {
		return core.Status{}, "", err
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if err := runCtx.Err(); err != nil {
		return core.Status{}, "", errors.Join(err, a.core.Stop())
	}
	st = a.core.Status()
	if !st.Running {
		return core.Status{}, "", core.ErrNotRunning
	}
	settings.Enabled = true
	settings.MixedPort = st.Ports.Mixed
	settings.ControllerPort = st.Ports.Controller
	settings.AIDedicatedPort = st.Ports.AIDedicated
	settings.SpeedTestPort = st.Ports.SpeedTest
	if st.Mode != "" {
		settings.Mode = st.Mode
	}
	var warns []string
	if err := configstore.SaveCoreSettings(settings); err != nil {
		warns = append(warns, "内核已启动，但保存设置失败")
	}
	if err := a.applyEnabledTargetsLocked(st.Ports.AIDedicated); err != nil {
		warns = append(warns, "内核已启动，但应用代理未能生效")
	}
	a.kickGeoDownload()
	if settings.SystemProxy {
		if err := a.enableSystemProxy(runCtx, st.Ports.Mixed); err != nil {
			warns = append(warns, "内核已启动，但系统代理未能开启")
		}
	}
	warn := strings.Join(warns, "；")
	msg := "内核已启动"
	if warn != "" {
		msg = warn
	}
	a.invalidateTrayState()
	a.routingEpoch.Add(1)
	a.broadcastCore("running", msg, 0, 0)
	return st, warn, nil
}

func (a *appRuntime) replaceStart(parent context.Context) (context.Context, context.CancelFunc) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancelStart != nil {
		a.cancelStart()
	}
	ctx, cancel := context.WithCancel(parent)
	a.cancelStart = cancel
	return ctx, cancel
}

func (a *appRuntime) enableSystemProxy(ctx context.Context, port int) error {
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.core == nil || !a.core.Status().Running || a.setProxy == nil || port <= 0 {
		return core.ErrNotRunning
	}
	if err := a.setProxy("127.0.0.1", port, ""); err != nil {
		return err
	}
	a.proxyActive.Store(true)
	return nil
}

func (a *appRuntime) candidateProxies() []string {
	if a != nil && a.proxyURLs != nil {
		return a.proxyURLs()
	}
	return reachableProxyURLs()
}

func (a *appRuntime) broadcastCore(phase, message string, downloaded, total int64) {
	if a == nil || a.hub == nil {
		return
	}
	a.hub.broadcast(sseEvent{
		Type: "core",
		Core: &coreEvent{Phase: phase, Message: message, Downloaded: downloaded, Total: total},
	})
}

func (a *appRuntime) snapshot() detector.SystemSnapshot {
	if a != nil && a.detect != nil {
		return a.detect()
	}
	return detector.DetectAll()
}

// reloadLive loads settings, copies the running core mode, applies mutate, and reloads when the core is running.
// A nil mutate does not save settings. A non-nil mutate saves before the reload.
// The caller holds opMu.
func (a *appRuntime) reloadLive(ctx context.Context, mutate func(*configstore.CoreSettings) error) error {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	if a != nil && a.core != nil {
		if mode := strings.TrimSpace(a.core.Status().Mode); mode != "" {
			settings.Mode = mode
		}
	}
	if mutate != nil {
		if err := mutate(&settings); err != nil {
			return err
		}
		if err := configstore.SaveCoreSettings(settings); err != nil {
			return err
		}
	}
	if a == nil || a.core == nil || !a.core.Status().Running {
		return nil
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return err
	}
	if err := a.core.Reload(ctx, a.coreParams(settings), providerSpecs(subs)); err != nil {
		return err
	}
	a.routingEpoch.Add(1)
	a.kickGeoDownload()
	return nil
}

// noteProviderCounts asks the controller for provider sizes outside opMu, then merges those counts onto the current list.
func (a *appRuntime) noteProviderCounts(ctx context.Context) {
	if a == nil || a.core == nil || !a.core.Status().Running {
		return
	}
	st := a.core.Status()
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return
	}
	counts, err := providerNodeCounts(ctx, st.Ports.Controller, settings.Secret)
	if err != nil {
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return
	}
	changed := false
	for i := range subs {
		n, ok := counts[subs[i].ID]
		if !ok || subs[i].NodeCount == n {
			continue
		}
		subs[i].NodeCount = n
		changed = true
	}
	if !changed {
		return
	}
	_ = configstore.SaveSubscriptions(subs)
}

func (a *appRuntime) coreMode() string {
	if a != nil && a.core != nil {
		if mode := strings.TrimSpace(a.core.Status().Mode); mode != "" {
			return mode
		}
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return ""
	}
	return settings.Mode
}

func reachableProxyURLs() []string {
	var builtinURL string
	client := detector.DetectAll().ActiveClient
	if client.ID == "builtin" && client.Running && client.MixedPort > 0 {
		host := client.ProxyHost
		if host == "" {
			host = "127.0.0.1"
		}
		builtinURL = fmt.Sprintf("http://%s:%d", host, client.MixedPort)
	}
	return collectCandidateProxies(builtinURL, sysproxy.ActiveProxyURL(), os.Getenv)
}

func collectCandidateProxies(builtinURL, activeSysProxy string, getenv func(string) string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		if !strings.Contains(s, "://") {
			s = "http://" + s
		}
		key := strings.ToLower(strings.TrimRight(s, "/"))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}
	add(builtinURL)
	add(activeSysProxy)
	if getenv != nil {
		for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
			add(getenv(k))
		}
	}
	return out
}

func providerSpecs(subs []configstore.Subscription) []core.ProviderSpec {
	out := make([]core.ProviderSpec, 0, len(subs))
	for _, sub := range subs {
		if !sub.Enabled || strings.TrimSpace(sub.ID) == "" {
			continue
		}
		out = append(out, core.ProviderSpec{
			ID:      sub.ID,
			Name:    sub.Name,
			Filter:  sub.Filter,
			Enabled: true,
		})
	}
	return out
}

func (a *appRuntime) coreParams(settings configstore.CoreSettings) core.ConfigParams {
	dir := ""
	if a != nil {
		dir = a.coreDir
	}
	cfg, _ := configstore.LoadConfig()
	return core.ConfigParams{
		MixedPort:       settings.MixedPort,
		ControllerPort:  settings.ControllerPort,
		AIDedicatedPort: settings.AIDedicatedPort,
		SpeedTestPort:   settings.SpeedTestPort,
		FixedPorts:      settings.FixedPorts,
		Secret:          settings.Secret,
		Mode:            settings.Mode,
		BypassCN:        settings.BypassCN,
		GeoReady:        core.GeoFilesReady(dir),
		EnabledAIApps:   cfg.EnabledAppIDs(),
		TunEnabled:      settings.TunEnabled,
		TunStack:        settings.TunStack,
		AppRoutes:       coreAppRoutes(cfg.AppRoutes),
		SiteRoutes:      cfg.SiteRoutes,
	}
}

func coreAppRoutes(in []configstore.AppRouteRule) []core.AppRoute {
	if len(in) == 0 {
		return nil
	}
	out := make([]core.AppRoute, 0, len(in))
	for _, rule := range in {
		out = append(out, core.AppRoute{
			ID: rule.ID, Name: rule.Name, ExeName: rule.ExeName, AppRoot: rule.AppRoot,
			MatchMode: rule.MatchMode, Policy: rule.Policy, Enabled: rule.Enabled, Node: rule.Node, Provider: rule.Provider,
		})
	}
	return out
}

func providerNodeCounts(ctx context.Context, port int, secret string) (map[string]int, error) {
	if port <= 0 {
		return nil, fmt.Errorf("controller port is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/providers/proxies", port), nil)
	if err != nil {
		return nil, err
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider http %d", resp.StatusCode)
	}
	var body struct {
		Providers map[string]struct {
			Proxies []struct {
				Name string `json:"name"`
			} `json:"proxies"`
		} `json:"providers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(body.Providers))
	for id, provider := range body.Providers {
		counts[id] = len(provider.Proxies)
	}
	return counts, nil
}
