package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/mihomo"
)

func TestSelectionSettingsPersistence(t *testing.T) {
	useTempConfig(t)
	cfg := mustAppConfig(t)
	defaults := configstore.DefaultSelectionPolicy()
	if defaults != (configstore.SelectionPolicy{DelayMinutes: 3, OptimizeMinutes: 5, RetrySeconds: 10, CooldownMinutes: 3, MinGain: 5, RespectManual: true}) {
		t.Fatal(defaults)
	}
	for _, daily := range []bool{false, true} {
		p, on, manual := cfg.Selection(daily)
		if p != defaults || !on || manual {
			t.Fatal(p, on, manual)
		}
	}
	cfg.AutoOptimizeNode = configstore.BoolPtr(false)
	cfg.CustomCursorExe = "preserve.exe"
	cfg.SetManualNode(false, "Tokyo")
	if err := configstore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(handleSaveConfig, `{"dailyRouting":{"delayMinutes":60,"retrySeconds":5,"cooldownMinutes":0,"minGain":0,"respectManual":false},"aiRouting":{"optimizeMinutes":1,"cooldownMinutes":30},"autoOptimizeDaily":false}`)
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	saved := mustAppConfig(t)
	d, on, manual := saved.Selection(true)
	if on || manual || d.DelayMinutes != 60 || d.OptimizeMinutes != 5 || d.RetrySeconds != 5 || d.RespectManual || d.CooldownMinutes != 0 || d.MinGain != 0 {
		t.Fatal(d, on, manual)
	}
	ai, on, manual := saved.Selection(false)
	if on || !manual || ai.OptimizeMinutes != 1 || ai.CooldownMinutes != 30 || ai.MinGain != 5 || !ai.RespectManual || saved.CustomCursorExe != "preserve.exe" {
		t.Fatal(ai, on, manual)
	}
	for _, body := range []string{
		`{"dailyRouting":{"delayMinutes":0}}`, `{"dailyRouting":{"optimizeMinutes":61}}`, `{"dailyRouting":{"retrySeconds":4}}`, `{"aiRouting":{"retrySeconds":61}}`,
		`{"aiRouting":{"cooldownMinutes":-1}}`, `{"aiRouting":{"minGain":31}}`, `{"dailyRouting":{"minGain":1.2}}`,
	} {
		if rec := postJSON(handleSaveConfig, body); rec.Code == 200 {
			t.Fatalf("accepted %s", body)
		}
	}
	if got := mustAppConfig(t); got.DailyRouting != d || got.AIRouting != ai {
		t.Fatal("invalid input changed saved policy")
	}
}

func TestIndependentSelectionSchedules(t *testing.T) {
	useTempConfig(t)
	const daily = core.ProxyGroupName
	const ai = mihomo.AIGroupName
	var mu sync.Mutex
	active := map[string]string{daily: "Slow", ai: "Slow"}
	probes := map[string]int{}
	switches := map[string]int{}
	failDaily := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/proxies":
			proxies := map[string]any{"Slow": map[string]any{"name": "Slow", "type": "Vless"}, "Fast": map[string]any{"name": "Fast", "type": "Vless"}}
			for group, now := range active {
				proxies[group] = map[string]any{"type": "Selector", "name": group, "now": now, "all": []string{"Slow", "Fast"}}
			}
			json.NewEncoder(w).Encode(map[string]any{"proxies": proxies})
		case strings.HasPrefix(r.URL.Path, "/group/"):
			group := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/group/"), "/delay")
			probes[group]++
			results := map[string]int{"Slow": 900, "Fast": 30}
			if failDaily && group == daily {
				delete(results, "Fast")
			}
			json.NewEncoder(w).Encode(results)
		case r.Method == "PUT":
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var req struct{ Name string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			active[group] = req.Name
			switches[group]++
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rt := &appRuntime{core: &fakeCore{running: true, mode: core.ModeRule, ports: core.Ports{Controller: mustPort(t, srv.URL)}},
		detect: func() detector.SystemSnapshot {
			return detector.SystemSnapshot{ActiveClient: detector.ProxyClientInfo{ID: "builtin", Running: true, ExternalController: srv.URL}}
		}}
	save := func(s string) {
		t.Helper()
		if rec := postJSON(handleSaveConfig, s); rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
	}
	save(`{"autoOptimizeNode":false,"dailyRouting":{"delayMinutes":1,"optimizeMinutes":2,"retrySeconds":7,"minGain":0},"aiRouting":{"delayMinutes":3,"optimizeMinutes":1}}`)
	var d, a selectionSchedule
	start := time.Unix(1000, 0)
	tick := func(seconds int) {
		t.Helper()
		now := func() time.Time { return start.Add(time.Duration(seconds) * time.Second) }
		cfg := mustAppConfig(t)
		rt.runSelection(t.Context(), daily, &d, cfg, now)
		rt.runSelection(t.Context(), ai, &a, cfg, now)
	}
	check := func(pd, pa, sd, sa int) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if probes[daily] != pd || probes[ai] != pa || switches[daily] != sd || switches[ai] != sa {
			t.Fatalf("probes=%v switches=%v, want %d %d %d %d", probes, switches, pd, pa, sd, sa)
		}
	}
	tick(0)
	check(1, 1, 1, 0)
	tick(59)
	check(1, 1, 1, 0)
	tick(60)
	check(2, 1, 1, 0)
	save(`{"autoOptimizeNode":true}`)
	tick(61)
	check(2, 1, 1, 1) // Reuses the dedicated probe, independent of daily cooldown.
	mu.Lock()
	failDaily = true
	mu.Unlock()
	tick(120)
	check(3, 1, 1, 1)
	tick(126)
	check(3, 1, 1, 1)
	tick(127)
	check(4, 1, 2, 1) // Current failed twice. Failover bypasses cooldown.
	if _, _, _, err := rt.selectRequestedNode("builtin", ai, "Slow"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := rt.selectRequestedNode("builtin", daily, "Fast"); err != nil {
		t.Fatal(err)
	}
	tick(200)
	tick(260)
	check(6, 2, 3, 2) // Manual choices on both channels remain untouched.
	save(`{"aiRouting":{"respectManual":false,"cooldownMinutes":0,"minGain":0}}`)
	tick(261)
	check(6, 2, 3, 3)
	cfg := mustAppConfig(t)
	if cfg.DailyManualNode != "Fast" || cfg.NodeSelectionMode != "auto" {
		t.Fatal("channel locks not isolated")
	}
}
