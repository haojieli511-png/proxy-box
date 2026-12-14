package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
)

func TestNetworkAndRoutingAPI(t *testing.T) {
	useTempConfig(t)
	s, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if err := configstore.SaveSubscriptions([]configstore.Subscription{
		{ID: "one", Name: "Primary", Enabled: true}, {ID: "two", Name: "Secondary", Enabled: true},
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+s.Secret {
			t.Error("missing token")
			http.Error(w, "", 401)
			return
		}
		switch r.URL.Path {
		case "/providers/proxies":
			fmt.Fprint(w, `{"providers":{"one":{"proxies":[{"name":"[Primary] Tokyo","type":"Vless"}]},"PROXY":{"proxies":[{"name":"DIRECT"}]}}}`)
		case "/connections":
			fmt.Fprint(w, `{"uploadTotal":100,"downloadTotal":800,"connections":[{"id":"a","upload":50,"download":200,"metadata":{"processPath":"C:\\private\\Editor.exe","host":"example.org","network":"tcp","inboundUser":"sensitive","destinationPort":"443"},"chains":["Tokyo","PROXY"],"rule":"ProcessPathRegex","rulePayload":"private"},{"id":"b","metadata":{"destinationPort":80,"destinationIP":"127.0.0.1"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	fc := &fakeCore{running: true, mode: "rule", ports: core.Ports{Controller: mustPort(t, srv.URL)}}
	rt := &appRuntime{core: fc}
	mux := http.NewServeMux()
	rt.registerApps(mux)
	req := func(method, path, body string, ok bool) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		b := w.Body.String()
		if (w.Code == 200) != ok || strings.Contains(b, s.Secret) {
			t.Fatalf("%s %d %s", path, w.Code, b)
		}
		return b
	}
	all := req("GET", "/api/connections", "", true)
	var snap mihomo.Snapshot
	if json.Unmarshal([]byte(all), &snap) != nil || len(snap.Connections) != 2 || snap.Connections[0].Process != "Editor.exe" || snap.Connections[1].Port != "80" || strings.Contains(all, "private") || strings.Contains(all, "sensitive") {
		t.Fatal(all)
	}
	if b := req("GET", "/api/connections?summary=1", "", true); strings.Contains(b, "example.org") || !strings.Contains(b, `"count":2`) {
		t.Fatal(b)
	}
	if b := req("GET", "/api/routes/targets", "", true); !strings.Contains(b, `"node":"Tokyo"`) || strings.Contains(b, "DIRECT") {
		t.Fatal(b)
	}
	const app = `{"id":"edit","exeName":"Editor.exe","matchMode":"name","enabled":true,"policy":"node","provider":"one","node":"Tokyo"}`
	req("POST", "/api/apps/routes", strings.Replace(app, "Tokyo", "Unknown", 1), false)
	req("POST", "/api/apps/routes", app, true)
	if len(fc.last.AppRoutes) != 1 || fc.last.AppRoutes[0].Node != "Tokyo" {
		t.Fatal(fc.last.AppRoutes)
	}
	const site = `{"domain":"GitHub.COM.","matchMode":"suffix","enabled":true,"policy":"node","provider":"one","node":"Tokyo"}`
	req("POST", "/api/routes/sites", site, true)
	if len(fc.last.SiteRoutes) != 1 || fc.last.SiteRoutes[0].Domain != "github.com" {
		t.Fatal(fc.last.SiteRoutes)
	}
	for _, bad := range []string{"http://foo.com", "bad.com,REJECT", "*.foo.bar", "127.0.0.1", "a..com", "-a.test"} {
		req("POST", "/api/routes/sites", strings.Replace(site, "GitHub.COM.", bad, 1), false)
	}
	fc.failReloads = 1
	req("DELETE", "/api/routes/sites", site, false)
	if !strings.Contains(req("GET", "/api/routes/sites", "", true), "github.com") {
		t.Fatal("site not restored")
	}
	req("POST", "/api/routes/sites", strings.Replace(site, "true", "false", 1), true)
	if len(fc.last.SiteRoutes) != 1 || fc.last.SiteRoutes[0].Enabled {
		t.Fatal(fc.last.SiteRoutes)
	}
	req("DELETE", "/api/routes/sites", site, true)
	if len(mustAppConfig(t).SiteRoutes) != 0 {
		t.Fatal("site still saved")
	}
	fc.running = false
	req("GET", "/api/connections", "", false)
	req("POST", "/api/apps/routes", `{"id":"edit","policy":"direct","enabled":true}`, true)
	if mustAppConfig(t).AppRoutes[0].Node != "" {
		t.Fatal("stale pin")
	}
}

func TestBackgroundPickRespectsManualLock(t *testing.T) {
	useTempConfig(t)
	if err := configstore.UpdateConfig(func(c *configstore.AppConfig) error {
		c.NodeSelectionMode = "manual"
		c.ManualNodeName = "JP"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{}
	if _, err := rt.optimize(t.Context(), mihomo.AIGroupName, true, false); err == nil || !strings.Contains(err.Error(), "关闭自动优选") {
		t.Fatalf("manual guard: %v", err)
	}
	if mustAppConfig(t).ManualNodeName != "JP" {
		t.Fatal("manual selection lost")
	}
}
