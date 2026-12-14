package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

func TestAppRoutesAndTunAPI(t *testing.T) {
	useTempConfig(t)
	rt := &appRuntime{core: &fakeCore{running: true, mode: core.ModeRule}}
	rec := postJSON(rt.handleAppRoutes, `{"id":"windsurf","name":"Windsurf","exeName":"Windsurf.exe","appRoot":"C:\\Program Files\\Windsurf","matchMode":"dir","policy":"dedicated","enabled":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"windsurf"`) {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	if rt.core.(*fakeCore).reloads != 1 {
		t.Fatalf("reloads %d", rt.core.(*fakeCore).reloads)
	}
	rec = postJSON(rt.handleAppRoutes, `{"id":"Bad ID","policy":"nope"}`)
	cfg, err := configstore.LoadConfig()
	if err != nil || len(cfg.AppRoutes) != 1 || cfg.AppRoutes[0].Policy != "dedicated" {
		t.Fatalf("cfg %+v %v body %s", cfg.AppRoutes, err, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/apps/routes", strings.NewReader(`{"id":"windsurf"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	rt.handleAppRoutes(rec, req)
	cfg, _ = configstore.LoadConfig()
	if len(cfg.AppRoutes) != 0 {
		t.Fatalf("left %+v", cfg.AppRoutes)
	}

	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.Enabled = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rt.ensureBinary = func(context.Context, string, []string, core.ProgressFunc) (string, error) {
		return "mihomo", nil
	}
	rt.core = &fakeCore{running: true, startErr: core.ErrTunServiceNotReady}
	rec = postJSON(rt.handleTunSet, `{"enabled":true,"stack":"gvisor"}`)
	if rec.Code == http.StatusOK {
		t.Fatalf("tun set should fail: %s", rec.Body.String())
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil || settings.TunEnabled {
		t.Fatalf("rolled back %+v %v", settings, err)
	}
}

func TestNormalizeAppRoutes(t *testing.T) {
	got := configstore.NormalizeAppRoutes([]configstore.AppRouteRule{
		{ID: "Windsurf", Policy: "dedicated", MatchMode: "", Enabled: true},
		{ID: "windsurf", Policy: "proxy", MatchMode: "dir"},
		{ID: "../x", Policy: "direct"},
		{ID: "ok", Policy: "nope"},
		{ID: "direct_app", Policy: "direct", MatchMode: "name", ExeName: "A.exe"},
	})
	if len(got) != 2 || got[0].ID != "windsurf" || got[0].MatchMode != "dir" || got[1].ID != "direct_app" {
		t.Fatalf("%+v", got)
	}
}

func TestManualRouteNameAndReloadRollback(t *testing.T) {
	useTempConfig(t)
	fc := &fakeCore{running: true}
	rt := &appRuntime{core: fc}
	path := "/usr/local/bin/sample"
	if runtime.GOOS == "windows" {
		path = "C:/Users/me/Downloads/sample.exe"
	}
	req, _ := json.Marshal(map[string]any{"exeName": path, "policy": "dedicated", "enabled": true})
	rec := postJSON(rt.handleAppRoutes, string(req))
	if rec.Code != 200 || len(fc.last.AppRoutes) != 1 {
		t.Fatal(rec.Body.String())
	}
	route := fc.last.AppRoutes[0]
	if route.MatchMode != "name" || route.ExeName != filepath.Base(path) {
		t.Fatalf("route %+v", route)
	}
	body, err := core.Render(fc.last, nil)
	if err != nil || !strings.Contains(body, "PROCESS-NAME,"+filepath.Base(path)+",") {
		t.Fatalf("render %v %s", err, body)
	}
	fc.failReloads = 1
	rec = postJSON(rt.handleAppRoutes, `{"id":"`+route.ID+`","policy":"direct","enabled":true}`)
	cfg := mustAppConfig(t)
	if rec.Code == 200 || len(cfg.AppRoutes) != 1 || cfg.AppRoutes[0].Policy != "dedicated" {
		t.Fatalf("status %d routes %+v", rec.Code, cfg.AppRoutes)
	}
}

func TestTunUninstallRestartFailureRestoresProxies(t *testing.T) {
	useTempConfig(t)
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.Enabled = true
		s.TunEnabled = true
		s.SystemProxy = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls []string
	f := &fakeCore{log: &calls, running: true, startErr: errors.New("restart failed")}
	rt := &appRuntime{core: f,
		restore:      func() error { calls = append(calls, "proxy"); return nil },
		restoreApps:  func() error { calls = append(calls, "apps"); return nil },
		uninstallTun: func() error { calls = append(calls, "uninstall"); return nil },
		proxyURLs:    func() []string { return nil },
		ensureBinary: func(context.Context, string, []string, core.ProgressFunc) (string, error) { return "fake", nil },
	}
	rec := postJSON(rt.handleTunUninstall, "{}")
	settings, err := configstore.LoadCoreSettings()
	if err != nil || settings.TunEnabled || f.running || rec.Code == 200 || !strings.Contains(rec.Body.String(), "重启失败") || strings.Join(calls, ",") != "proxy,apps,stop,uninstall" {
		t.Fatalf("status=%d %s calls=%v running=%v tun=%v err=%v", rec.Code, rec.Body.String(), calls, f.running, settings.TunEnabled, err)
	}
}
