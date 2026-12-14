package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/subscription"
)

var subIDRe = regexp.MustCompile(`^[a-z0-9_-]+$`)

type coreSettingsView struct {
	Enabled         bool   `json:"enabled"`
	MixedPort       int    `json:"mixedPort"`
	ControllerPort  int    `json:"controllerPort"`
	AIDedicatedPort int    `json:"aiDedicatedPort"`
	SpeedTestPort   int    `json:"speedTestPort"`
	Mode            string `json:"mode"`
	BypassCN        bool   `json:"bypassCN"`
	SystemProxy     bool   `json:"systemProxy"`
}

type coreStatusResponse struct {
	OK                bool             `json:"ok"`
	Running           bool             `json:"running"`
	PID               int              `json:"pid"`
	Version           string           `json:"version"`
	Mode              string           `json:"mode"`
	MixedPort         int              `json:"mixedPort"`
	ControllerPort    int              `json:"controllerPort"`
	AIDedicatedPort   int              `json:"aiDedicatedPort"`
	SpeedTestPort     int              `json:"speedTestPort"`
	Settings          coreSettingsView `json:"settings"`
	SystemProxyActive bool             `json:"systemProxyActive"`
	GeoReady          bool             `json:"geoReady"`
	GeoDownloading    bool             `json:"geoDownloading"`
	GeoError          string           `json:"geoError"`
	Warning           string           `json:"warning,omitempty"`
}

type subsResponse struct {
	Subscriptions []configstore.Subscription `json:"subscriptions"`
}

type subUpdateItem struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// subPersistError means the subscription file could not be saved.
// The download error is separate so a batch update can continue.
type subPersistError struct{ err error }

func (e *subPersistError) Error() string {
	if e == nil || e.err == nil {
		return "保存订阅失败"
	}
	return e.err.Error()
}

func (e *subPersistError) Unwrap() error { return e.err }

type subsUpdateResponse struct {
	Subscriptions []configstore.Subscription `json:"subscriptions"`
	Results       []subUpdateItem            `json:"results"`
}

type subResponse struct {
	OK           bool                     `json:"ok"`
	Subscription configstore.Subscription `json:"subscription"`
}

type modeResponse struct {
	OK     bool   `json:"ok"`
	Mode   string `json:"mode"`
	Global string `json:"global,omitempty"`
}

type sysproxyResponse struct {
	OK          bool `json:"ok"`
	SystemProxy bool `json:"systemProxy"`
}

type importResponse struct {
	OK   bool   `json:"ok"`
	Path string `json:"path"`
}

type browseResponse struct {
	Path string `json:"path"`
}

type nodeDelayResponse struct {
	OK       bool   `json:"ok"`
	NodeName string `json:"nodeName"`
	DelayMs  int    `json:"delayMs"`
	Tested   bool   `json:"tested"`
}

func viewSettings(s configstore.CoreSettings) coreSettingsView {
	return coreSettingsView{
		Enabled:         s.Enabled,
		MixedPort:       s.MixedPort,
		ControllerPort:  s.ControllerPort,
		AIDedicatedPort: s.AIDedicatedPort,
		SpeedTestPort:   s.SpeedTestPort,
		Mode:            s.Mode,
		BypassCN:        s.BypassCN,
		SystemProxy:     s.SystemProxy,
	}
}

func (a *appRuntime) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/subs", a.handleSubs)
	mux.HandleFunc("/api/subs/update", a.handleSubsUpdate)
	mux.HandleFunc("/api/core/status", a.handleCoreStatus)
	mux.HandleFunc("/api/core/bypass-cn", a.handleBypassCN)
	mux.HandleFunc("/api/core/start", a.handleCoreStart)
	mux.HandleFunc("/api/core/stop", a.handleCoreStop)
	mux.HandleFunc("/api/core/ports", a.handleCorePorts)
	mux.HandleFunc("/api/core/mode", a.handleCoreMode)
	mux.HandleFunc("/api/core/import-binary", a.handleImportBinary)
	mux.HandleFunc("/api/browse-core", a.handleBrowseCore)
	mux.HandleFunc("/api/sysproxy/set", a.handleSysproxySet)
	mux.HandleFunc("/api/nodes/list", a.handleNodesList)
	mux.HandleFunc("/api/nodes/select", a.handleNodesSelect)
	mux.HandleFunc("/api/nodes/test", a.handleNodesTest)
	a.registerSpeedTest(mux)
	a.registerApps(mux)
	a.registerTun(mux)
}

func (a *appRuntime) coreStatusResponse() (coreStatusResponse, error) {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return coreStatusResponse{}, err
	}
	st := core.Status{}
	if a != nil && a.core != nil {
		st = a.core.Status()
	}
	mode := settings.Mode
	mixed, ctrl, ai, speed := settings.MixedPort, settings.ControllerPort, settings.AIDedicatedPort, settings.SpeedTestPort
	if st.Mode != "" {
		mode = st.Mode
	}
	if st.Running {
		if st.Ports.Mixed > 0 {
			mixed = st.Ports.Mixed
		}
		if st.Ports.Controller > 0 {
			ctrl = st.Ports.Controller
		}
		if st.Ports.AIDedicated > 0 {
			ai = st.Ports.AIDedicated
		}
		if st.Ports.SpeedTest > 0 {
			speed = st.Ports.SpeedTest
		}
	}
	settings.Mode = mode
	ready, busy, geoErr := false, false, ""
	if a != nil {
		ready, busy, geoErr = a.geoView()
	}
	return coreStatusResponse{
		OK:                true,
		Running:           st.Running,
		PID:               st.PID,
		Version:           st.Version,
		Mode:              mode,
		MixedPort:         mixed,
		ControllerPort:    ctrl,
		AIDedicatedPort:   ai,
		SpeedTestPort:     speed,
		Settings:          viewSettings(settings),
		SystemProxyActive: st.Running && a.proxyActive.Load(),
		GeoReady:          ready,
		GeoDownloading:    busy,
		GeoError:          geoErr,
	}, nil
}

func (a *appRuntime) handleCoreStatus(rw http.ResponseWriter, r *http.Request) {
	body, err := a.coreStatusResponse()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, body)
}

func (a *appRuntime) handleCoreStart(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	_, warn, err := a.startConfigured(r.Context(), true)
	if err != nil {
		if errors.Is(err, core.ErrAlreadyRunning) {
			body, statusErr := a.coreStatusResponse()
			if statusErr != nil {
				writeUserErr(rw, statusErr)
				return
			}
			writeJSON(rw, http.StatusOK, body)
			return
		}
		if !errors.Is(err, context.Canceled) {
			a.broadcastCore("error", startFailure(err), 0, 0)
		}
		writeErr(rw, errors.New(startFailure(err)))
		return
	}
	body, err := a.coreStatusResponse()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	body.Warning = warn
	writeJSON(rw, http.StatusOK, body)
}

func (a *appRuntime) handleCoreStop(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	if err := a.stopCore(true); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func (a *appRuntime) handleCoreMode(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	resp, err := a.applyCoreMode(r.Context(), req.Mode)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, resp)
}

func (a *appRuntime) applyCoreMode(ctx context.Context, mode string) (modeResponse, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	a.opMu.Lock()
	err := a.core.SwitchMode(ctx, mode)
	if err != nil {
		a.opMu.Unlock()
		return modeResponse{}, err
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		a.opMu.Unlock()
		return modeResponse{}, err
	}
	settings.Mode = mode
	err = configstore.SaveCoreSettings(settings)
	a.opMu.Unlock()
	if err != nil {
		return modeResponse{}, err
	}
	a.invalidateTrayState()
	resp := modeResponse{OK: true, Mode: mode}
	if mode == core.ModeGlobal {
		target, selErr := a.followGlobal()
		if selErr != nil {
			return modeResponse{}, selErr
		}
		resp.Global = target
	}
	return resp, nil
}

func (a *appRuntime) followGlobal() (string, error) {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return "", err
	}
	st := a.core.Status()
	mc := mihomo.NewClient(fmt.Sprintf("127.0.0.1:%d", st.Ports.Controller), settings.Secret)
	delayCfg, _ := configstore.LoadConfig()
	mc.SetDelayTestURL(delayCfg.DelayTestURL)
	if !mc.Available() {
		return "", errors.New("未能连接到内置内核")
	}
	target := core.ProxyGroupName
	if res, listErr := mc.ListGroupNodes(core.ProxyGroupName, false); listErr == nil && res != nil && strings.TrimSpace(res.CurrentSelect) != "" {
		target = res.CurrentSelect
	}
	if err := mc.SelectGroupNode("GLOBAL", target); err != nil {
		if target != core.ProxyGroupName {
			if err2 := mc.SelectGroupNode("GLOBAL", core.ProxyGroupName); err2 == nil {
				return core.ProxyGroupName, nil
			}
		}
		return "", err
	}
	return target, nil
}

func (a *appRuntime) handleImportBinary(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		writeUserErr(rw, errors.New("请选择 mihomo.exe 或 zip 压缩包"))
		return
	}
	path, err := a.importBinary(req.Path, a.coreDir)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, importResponse{OK: true, Path: path})
}

func (a *appRuntime) handleBrowseCore(rw http.ResponseWriter, r *http.Request) {
	writeJSON(rw, http.StatusOK, browseResponse{Path: openFileDialogCore()})
}

func (a *appRuntime) handleSysproxySet(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	on, err := a.applySystemProxy(req.Enable)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, sysproxyResponse{OK: true, SystemProxy: on})
}

func (a *appRuntime) applySystemProxy(enable bool) (bool, error) {
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	if enable {
		if a.core == nil || !a.core.Status().Running || a.setProxy == nil {
			return false, errors.New("内核未运行，不能开启系统代理")
		}
		settings, err := configstore.LoadCoreSettings()
		if err != nil {
			return false, err
		}
		port := settings.MixedPort
		if st := a.core.Status(); st.Ports.Mixed > 0 {
			port = st.Ports.Mixed
		}
		if port <= 0 {
			return false, errors.New("内核未运行，不能开启系统代理")
		}
		if err := a.setProxy("127.0.0.1", port, ""); err != nil {
			return false, err
		}
	} else if a.restore != nil {
		if err := a.restore(); err != nil {
			return false, err
		}
	}
	a.proxyActive.Store(enable)
	a.invalidateTrayState()
	if err := configstore.UpdateCoreSettings(func(settings *configstore.CoreSettings) error {
		settings.SystemProxy = enable
		return nil
	}); err != nil {
		return false, err
	}
	return enable, nil
}

func (a *appRuntime) handleSubs(rw http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		subs, err := configstore.LoadSubscriptions()
		if err != nil {
			writeUserErr(rw, err)
			return
		}
		writeJSON(rw, http.StatusOK, subsResponse{Subscriptions: subs})
	case http.MethodPost:
		a.createSub(rw, r)
	case http.MethodPut:
		a.updateSubFields(rw, r)
	case http.MethodDelete:
		a.deleteSub(rw, r)
	default:
		writeUserErr(rw, errors.New("不支持的请求方法"))
	}
}

func (a *appRuntime) createSub(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		Name              string `json:"name"`
		URL               string `json:"url"`
		UserAgent         string `json:"userAgent"`
		Filter            string `json:"filter"`
		Enabled           *bool  `json:"enabled"`
		UpdateIntervalMin int    `json:"updateIntervalMin"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	if err := validateSubURL(req.URL); err != nil {
		writeUserErr(rw, err)
		return
	}
	id, err := configstore.NewSubscriptionID()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "订阅"
	}
	sub := configstore.Subscription{
		ID:                id,
		Name:              name,
		URL:               strings.TrimSpace(req.URL),
		UserAgent:         strings.TrimSpace(req.UserAgent),
		Filter:            req.Filter,
		Enabled:           enabled,
		UpdateIntervalMin: nonNegative(req.UpdateIntervalMin),
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	subs = append(subs, sub)
	if err := configstore.SaveSubscriptions(subs); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, subResponse{OK: true, Subscription: sub})
}

func (a *appRuntime) updateSubFields(rw http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &raw); err != nil {
		writeUserErr(rw, err)
		return
	}
	var id string
	if v, ok := raw["id"]; ok {
		if err := json.Unmarshal(v, &id); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	id = strings.TrimSpace(id)
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	idx := subIndex(subs, id)
	if idx < 0 {
		writeUserErr(rw, errors.New("订阅不存在"))
		return
	}
	sub := subs[idx]
	if v, ok := raw["name"]; ok {
		if err := json.Unmarshal(v, &sub.Name); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	if v, ok := raw["url"]; ok {
		var next string
		if err := json.Unmarshal(v, &next); err != nil {
			writeUserErr(rw, err)
			return
		}
		if err := validateSubURL(next); err != nil {
			writeUserErr(rw, err)
			return
		}
		sub.URL = strings.TrimSpace(next)
	}
	if v, ok := raw["userAgent"]; ok {
		var ua string
		if err := json.Unmarshal(v, &ua); err != nil {
			writeUserErr(rw, err)
			return
		}
		sub.UserAgent = strings.TrimSpace(ua)
	}
	if v, ok := raw["filter"]; ok {
		if err := json.Unmarshal(v, &sub.Filter); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	if v, ok := raw["enabled"]; ok {
		if err := json.Unmarshal(v, &sub.Enabled); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	if v, ok := raw["updateIntervalMin"]; ok {
		if err := json.Unmarshal(v, &sub.UpdateIntervalMin); err != nil {
			writeUserErr(rw, err)
			return
		}
		sub.UpdateIntervalMin = nonNegative(sub.UpdateIntervalMin)
	}
	var data []byte
	if sub.URL != subs[idx].URL {
		var result subscription.UpdateResult
		result, data, err = subscription.Fetch(r.Context(), sub, a.candidateProxies())
		if err != nil {
			writeUserErr(rw, err)
			return
		}
		sub.NodeCount, sub.Usage, sub.UpdatedAt, sub.LastError = result.NodeCount, result.Usage, time.Now(), ""
	}
	sub, err = a.commitSubEdit(r.Context(), subs[idx], sub, data)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	a.noteProviderCounts(r.Context())
	writeJSON(rw, http.StatusOK, subResponse{OK: true, Subscription: sub})
}

// commitSubEdit publishes a URL and its provider together. Other subscriptions
// and completed background refreshes may have changed while fetching the URL.
func (a *appRuntime) commitSubEdit(ctx context.Context, old, next configstore.Subscription, data []byte) (configstore.Subscription, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return next, err
	}
	idx := subIndex(subs, old.ID)
	if idx < 0 {
		return next, errors.New("订阅不存在")
	}
	cur := subs[idx]
	if cur.URL != old.URL || cur.UserAgent != old.UserAgent || cur.Enabled != old.Enabled ||
		cur.Name != old.Name || cur.Filter != old.Filter || cur.UpdateIntervalMin != old.UpdateIntervalMin {
		return next, errors.New("订阅已被修改，请刷新后重试")
	}
	var undo func() error
	if data != nil {
		undo, err = a.replaceProvider(next.ID, data)
		if err != nil {
			return next, err
		}
	} else {
		next.NodeCount, next.Usage, next.UpdatedAt, next.LastError = cur.NodeCount, cur.Usage, cur.UpdatedAt, cur.LastError
	}
	subs[idx] = next
	err = configstore.SaveSubscriptions(subs)
	if err == nil {
		err = a.reloadLive(ctx, nil)
		if err != nil {
			subs[idx] = cur
			err = errors.Join(err, configstore.SaveSubscriptions(subs))
		}
	}
	if err != nil && undo != nil {
		err = errors.Join(err, undo())
	}
	return next, err
}

// Caller holds opMu and passes the ID validated by subscription.Fetch.
func (a *appRuntime) replaceProvider(id string, data []byte) (func() error, error) {
	path := filepath.Join(a.coreDir, "providers", id+".txt")
	old, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return nil, err
	}
	if err := configstore.WriteAtomic(path, data); err != nil {
		return nil, err
	}
	return func() error {
		if missing {
			return os.Remove(path)
		}
		return configstore.WriteAtomic(path, old)
	}, nil
}

func (a *appRuntime) deleteSub(rw http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		var req struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		id = strings.TrimSpace(req.ID)
	}
	if !subIDRe.MatchString(id) {
		writeUserErr(rw, errors.New("订阅标识无效"))
		return
	}
	a.opMu.Lock()
	locked := true
	defer func() {
		if locked {
			a.opMu.Unlock()
		}
	}()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	idx := subIndex(subs, id)
	if idx < 0 {
		writeUserErr(rw, errors.New("订阅不存在"))
		return
	}
	subs = append(subs[:idx], subs[idx+1:]...)
	if err := configstore.SaveSubscriptions(subs); err != nil {
		writeUserErr(rw, err)
		return
	}
	_ = os.Remove(filepath.Join(a.coreDir, "providers", id+".txt"))
	if err := a.reloadLive(r.Context(), nil); err != nil {
		writeUserErr(rw, err)
		return
	}
	a.opMu.Unlock()
	locked = false
	a.noteProviderCounts(r.Context())
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func (a *appRuntime) handleSubsUpdate(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	}
	id := strings.TrimSpace(req.ID)
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	var targets []configstore.Subscription
	for _, sub := range subs {
		if (id == "" && sub.Enabled) || (id != "" && sub.ID == id) {
			targets = append(targets, sub)
		}
	}
	if id != "" && len(targets) == 0 {
		writeUserErr(rw, errors.New("订阅不存在"))
		return
	}
	if len(targets) == 0 {
		writeUserErr(rw, errors.New("没有启用的订阅"))
		return
	}
	updated := make([]configstore.Subscription, 0, len(targets))
	results := make([]subUpdateItem, 0, len(targets))
	for _, sub := range targets {
		done := a.beginSub(sub.ID)
		if done == nil {
			if id != "" {
				writeUserErr(rw, errors.New("订阅正在更新"))
				return
			}
			results = append(results, subUpdateItem{ID: sub.ID, OK: false, Error: "订阅正在更新"})
			continue
		}
		next, upErr := a.updateSubscription(r.Context(), sub)
		done()
		if upErr != nil {
			var persist *subPersistError
			if errors.As(upErr, &persist) {
				writeUserErr(rw, upErr)
				return
			}
			if id != "" {
				writeUserErr(rw, upErr)
				return
			}
			results = append(results, subUpdateItem{ID: sub.ID, OK: false, Error: next.LastError})
			continue
		}
		updated = append(updated, next)
		results = append(results, subUpdateItem{ID: sub.ID, OK: true})
	}
	if id == "" && len(updated) == 0 {
		subs, err = configstore.LoadSubscriptions()
	} else {
		subs, err = a.reloadSubs(r.Context())
	}
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	if id != "" {
		if idx := subIndex(subs, id); idx >= 0 {
			writeJSON(rw, http.StatusOK, subResponse{OK: true, Subscription: subs[idx]})
			return
		}
		writeJSON(rw, http.StatusOK, subsResponse{Subscriptions: updated})
		return
	}
	writeJSON(rw, http.StatusOK, subsUpdateResponse{Subscriptions: subs, Results: results})
}

// updateSubscription downloads one subscription, writes its provider file, and stores the node count.
// A download failure is saved on LastError and returned. A save failure is a subPersistError.
// Only the result fields are written back. A subscription deleted during the download stays deleted.
func (a *appRuntime) updateSubscription(ctx context.Context, sub configstore.Subscription) (configstore.Subscription, error) {
	res, data, fetchErr := subscription.Fetch(ctx, sub, a.candidateProxies())
	a.opMu.Lock()
	defer a.opMu.Unlock()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return sub, &subPersistError{err: err}
	}
	idx := subIndex(subs, sub.ID)
	if idx < 0 {
		return sub, fetchErr
	}
	cur := subs[idx]
	if cur.URL != sub.URL || cur.UserAgent != sub.UserAgent {
		cur.LastError = "订阅地址或请求参数已变更，已丢弃旧下载"
		return cur, errors.New(cur.LastError)
	}
	var undo func() error
	if fetchErr == nil {
		undo, err = a.replaceProvider(sub.ID, data)
		if err != nil {
			return cur, &subPersistError{err: err}
		}
		cur.NodeCount, cur.Usage, cur.UpdatedAt = res.NodeCount, res.Usage, time.Now()
	}
	cur.LastError = publicErr(fetchErr)
	subs[idx] = cur
	if err := configstore.SaveSubscriptions(subs); err != nil {
		if undo != nil {
			err = errors.Join(err, undo())
		}
		return cur, &subPersistError{err: err}
	}
	return cur, fetchErr
}

// reloadSubs hot-reloads the running core from the saved subscriptions and returns the stored list.
func (a *appRuntime) reloadSubs(ctx context.Context) ([]configstore.Subscription, error) {
	a.opMu.Lock()
	err := a.reloadLive(ctx, nil)
	a.opMu.Unlock()
	if err != nil {
		return nil, err
	}
	a.noteProviderCounts(ctx)
	return configstore.LoadSubscriptions()
}

func (a *appRuntime) handleNodesList(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		TestDelay bool   `json:"testDelay"`
		Group     string `json:"group"`
		Client    string `json:"client"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	snap := a.snapshot()
	client, err := nodeClient(snap, req.Client)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	res, err := listClientGroup(client, req.Group, req.TestDelay)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	mergeSpeedCache(res, a.speedCache())
	writeJSON(rw, http.StatusOK, res)
}

func (a *appRuntime) handleNodesTest(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Client   string `json:"client"`
		NodeName string `json:"nodeName"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	name := strings.TrimSpace(req.NodeName)
	if name == "" {
		writeUserErr(rw, errors.New("请指定节点"))
		return
	}
	client, err := nodeClient(a.snapshot(), req.Client)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	mc, err := groupClient(client)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, nodeDelayResponse{
		OK:       true,
		NodeName: name,
		DelayMs:  mc.TestNodeDelay(name),
		Tested:   true,
	})
}

func (a *appRuntime) handleNodesSelect(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeName string `json:"nodeName"`
		Group    string `json:"group"`
		Client   string `json:"client"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	msg, live, fresh, err := a.selectRequestedNode(req.Client, req.Group, req.NodeName)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  msg,
		"live":     live,
		"snapshot": fresh,
	})
}

func (a *appRuntime) selectRequestedNode(clientID, group, node string) (string, *mihomo.LiveNodeStatus, detector.SystemSnapshot, error) {
	group = strings.TrimSpace(group)
	if group == "" {
		group = mihomo.AIGroupName
	}
	picker := a.picker(group)
	picker.mu.Lock()
	defer picker.mu.Unlock()
	client, err := nodeClient(a.snapshot(), clientID)
	if err != nil {
		return "", nil, detector.SystemSnapshot{}, err
	}
	live, err := a.selectClientGroup(client, group, node)
	if err != nil {
		return "", nil, detector.SystemSnapshot{}, err
	}
	if group == core.ProxyGroupName || group == mihomo.AIGroupName {
		daily := group == core.ProxyGroupName
		manual := strings.TrimSpace(node)
		if (daily && manual == core.BrowsingAutoName) || (!daily && manual == clashscript.AIAutoName) {
			manual = ""
		}
		if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
			cfg.SetManualNode(daily, manual)
			return nil
		}); err != nil {
			return "", live, detector.SystemSnapshot{}, err
		}
		picker.lastSwitch = time.Now()
	}
	fresh := a.snapshot()
	msg := nodeSelectMessage(group, node, live)
	if a.hub != nil {
		a.hub.broadcast(sseEvent{
			Type:       "sync",
			Reason:     msg,
			ShouldDiag: true,
			Snapshot:   &fresh,
		})
	}
	a.invalidateTrayState()
	return msg, live, fresh, nil
}

func nodeClient(snap detector.SystemSnapshot, _ string) (detector.ProxyClientInfo, error) {
	client := snap.ActiveClient
	if client.ID != "builtin" || !client.Running {
		return detector.ProxyClientInfo{}, errors.New("内置内核未运行")
	}
	return client, nil
}

func listClientGroup(client detector.ProxyClientInfo, group string, testDelay bool) (*mihomo.NodeListResult, error) {
	group = strings.TrimSpace(group)
	if group == "" || group == mihomo.AIGroupName {
		return detector.ListClientNodes(client, testDelay)
	}
	mc, err := groupClient(client)
	if err != nil {
		return nil, err
	}
	return mc.ListGroupNodes(group, testDelay)
}

func (a *appRuntime) selectClientGroup(client detector.ProxyClientInfo, group, node string) (*mihomo.LiveNodeStatus, error) {
	node = strings.TrimSpace(node)
	if node == "" {
		return nil, errors.New("请指定节点")
	}
	group = strings.TrimSpace(group)
	if group == "" {
		group = mihomo.AIGroupName
	}
	mc, err := groupClient(client)
	if err != nil {
		return nil, err
	}
	if err := mc.SelectGroupNode(group, node); err != nil {
		return nil, err
	}
	if group == core.ProxyGroupName && a.coreMode() == core.ModeGlobal {
		if err := mc.SelectGroupNode("GLOBAL", node); err != nil {
			if err2 := mc.SelectGroupNode("GLOBAL", core.ProxyGroupName); err2 != nil {
				return nil, err
			}
		}
	}
	live := mc.GetLiveStatus()
	return &live, nil
}

func groupClient(client detector.ProxyClientInfo) (*mihomo.Client, error) {
	mc := mihomo.NewClient(client.ExternalController, client.Secret)
	delayCfg, _ := configstore.LoadConfig()
	mc.SetDelayTestURL(delayCfg.DelayTestURL)
	if !mc.Available() {
		return nil, fmt.Errorf("未能连接到 %s 内核控制接口", client.Name)
	}
	return mc, nil
}

func nodeSelectMessage(group, node string, live *mihomo.LiveNodeStatus) string {
	if group == "" || group == mihomo.AIGroupName {
		resolved := node
		if live != nil && live.ResolvedNode != "" {
			resolved = live.ResolvedNode
		}
		if node == clashscript.AIAutoName {
			return fmt.Sprintf("Proxy Box 专属通道已切回自动优选：%s", resolved)
		}
		return fmt.Sprintf("Proxy Box 专属通道已锁定节点：%s", resolved)
	}
	shown := node
	if node == core.BrowsingAutoName && live != nil && live.ExternalNode != "" {
		shown = live.ExternalNode
	}
	return fmt.Sprintf("已切换 %s 节点：%s", group, shown)
}

func validateSubURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("订阅地址无效，需要 http 或 https 链接")
	}
	return nil
}

func subIndex(subs []configstore.Subscription, id string) int {
	for i := range subs {
		if subs[i].ID == id {
			return i
		}
	}
	return -1
}

func nonNegative(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func writeUserErr(rw http.ResponseWriter, err error) {
	writeErr(rw, errors.New(publicErr(err)))
}
