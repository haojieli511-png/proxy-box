package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"proxy-box/internal/mihomo"
)

func TestBinarySHA256IsTheExtractedExecutable(t *testing.T) {
	for _, target := range []string{"windows/amd64", "windows/arm64", "darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"} {
		parts := strings.Split(target, "/")
		asset, ok := LookupAsset(parts[0], parts[1])
		if !ok || len(asset.BinarySHA256) != 64 || strings.EqualFold(asset.BinarySHA256, asset.SHA256) {
			t.Fatalf("%s binary hash %q archive %q", target, asset.BinarySHA256, asset.SHA256)
		}
	}
}

func TestAppRoutesRenderBeforeBuiltinRules(t *testing.T) {
	rules := renderRules([]string{"cursor"}, []AppRoute{
		{Enabled: false, Policy: "proxy", ExeName: "Skip.exe", MatchMode: "name"},
		{Enabled: true, Policy: "dedicated", MatchMode: "dir", AppRoot: `C:\Program Files\Windsurf`},
		{Enabled: true, Policy: "proxy", MatchMode: "name", ExeName: "Discord.exe"},
		{Enabled: true, Policy: "direct", MatchMode: "dir", AppRoot: "bad\nroot", ExeName: "X.exe"},
	}, false, false)
	joined := strings.Join(rules, "\n")
	self := rules[5]
	if !strings.HasPrefix(self, "PROCESS-NAME,") || !strings.HasSuffix(self, ","+mihomo.AIGroupName) {
		t.Fatalf("self %s", self)
	}
	dirRule := rules[6]
	if !strings.HasPrefix(dirRule, "PROCESS-PATH-REGEX,(?i)^") || !strings.Contains(dirRule, `Program Files\\Windsurf`) || !strings.HasSuffix(dirRule, `[\\/].*,`+mihomo.AIGroupName) {
		t.Fatalf("dir %s", dirRule)
	}
	if rules[7] != "PROCESS-NAME,Discord.exe,PROXY" {
		t.Fatalf("name %s", rules[7])
	}
	if strings.Contains(joined, "bad") || strings.Contains(joined, "Skip.exe") {
		t.Fatal(joined)
	}
	discord := strings.Index(joined, "PROCESS-NAME,Discord.exe,PROXY")
	domain := strings.Index(joined, "DOMAIN-SUFFIX,")
	if discord < 0 || domain < 0 || discord > domain {
		t.Fatal(joined)
	}
}

func TestTUNRenderStaysOffUnlessEnabled(t *testing.T) {
	off, err := Render(ConfigParams{Secret: "s", Mode: ModeRule}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(off, "dns:\n  enable: false\n") || strings.Contains(off, "\ntun:\n") || strings.Contains(off, "fake-ip") {
		t.Fatalf("off =\n%s", off)
	}
	on, err := Render(ConfigParams{Secret: "s", Mode: ModeRule, TunEnabled: true, TunStack: "gvisor"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{
		"enable: true",
		"enhanced-mode: fake-ip",
		"fake-ip-range: 198.18.0.1/16",
		"*.lan",
		"223.5.5.5",
		"https://doh.pub/dns-query",
		"stack: gvisor",
		"auto-route: true",
		"dns-hijack:",
		"tcp://any:53",
		"strict-route: false",
		"192.168.0.0/16",
	} {
		if !strings.Contains(on, needle) {
			t.Fatalf("missing %s\n%s", needle, on)
		}
	}
}

func TestManagerTunServiceRequired(t *testing.T) {
	dir := t.TempDir()
	bin := writeHeaderBinary(t, dir)
	m := NewManager(dir)
	_, err := m.Start(t.Context(), bin, ConfigParams{Secret: "s", Mode: ModeRule, TunEnabled: true}, nil)
	if err != ErrTunServiceNotReady {
		t.Fatalf("err %v", err)
	}
	fake := &recordingTun{}
	m.SetTunController(fake)
	_, err = m.Start(t.Context(), bin, ConfigParams{Secret: "s", Mode: ModeRule, TunEnabled: true}, nil)
	if err != ErrTunServiceNotReady || fake.starts != 1 {
		t.Fatalf("start err %v starts %d", err, fake.starts)
	}
	if err := m.Stop(); err != nil || fake.stops != 0 {
		t.Fatalf("stop %v stops %d", err, fake.stops)
	}
}

type recordingTun struct {
	starts int
	stops  int
	err    error
}

func (r *recordingTun) Start(context.Context, string, string, int) error {
	r.starts++
	if r.err != nil {
		return r.err
	}
	return ErrTunServiceNotReady
}

func (r *recordingTun) Running(context.Context) (bool, error) { return false, nil }

func (r *recordingTun) Stop(context.Context) error {
	r.stops++
	return nil
}

type okTun struct {
	starts int
	stops  int
}

func (t *okTun) Start(context.Context, string, string, int) error {
	t.starts++
	return nil
}

func (t *okTun) Running(context.Context) (bool, error) { return true, nil }

func (t *okTun) Stop(context.Context) error {
	t.stops++
	return nil
}

func TestManagerTunReloadAndSwitchMode(t *testing.T) {
	var putHits, patchHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-tun" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"version":"v1.19.34"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/configs":
			putHits++
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/configs":
			patchHits++
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctrlPort := srv.Listener.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	bin := writeHeaderBinary(t, dir)
	m := NewManager(dir)
	fake := &okTun{}
	m.SetTunController(fake)

	// Start via TUN controller (m.run == nil, m.viaTun == true).
	// Note: Start uses AllocatePorts, so inject running TUN state directly via Start with controller port
	// or test after setting ports to the fake server's port.
	m.mu.Lock()
	m.phase = phaseRunning
	m.viaTun = true
	m.ports = Ports{Mixed: 27890, Controller: ctrlPort, AIDedicated: 27892, SpeedTest: 27893}
	m.params = ConfigParams{Secret: "secret-tun", Mode: ModeRule, TunEnabled: true, MixedPort: 27890, ControllerPort: ctrlPort, AIDedicatedPort: 27892, SpeedTestPort: 27893}
	m.configPath = dir + "/config.yaml"
	m.binaryPath = bin
	m.version = "v1.19.34"
	m.mu.Unlock()

	if err := m.Reload(t.Context(), ConfigParams{Secret: "secret-tun", Mode: ModeRule, TunEnabled: true}, nil); err != nil {
		t.Fatalf("Reload in TUN mode failed: %v", err)
	}
	if putHits != 1 {
		t.Fatalf("expected 1 PUT /configs, got %d", putHits)
	}
	if err := m.SwitchMode(t.Context(), ModeGlobal); err != nil {
		t.Fatalf("SwitchMode in TUN mode failed: %v", err)
	}
	if patchHits != 1 {
		t.Fatalf("expected 1 PATCH /configs, got %d", patchHits)
	}
	if st := m.Status(); !st.Running || st.Mode != ModeGlobal {
		t.Fatalf("status after SwitchMode: %+v", st)
	}
	if err := m.Stop(); err != nil || fake.stops != 1 {
		t.Fatalf("Stop in TUN mode: err=%v stops=%d", err, fake.stops)
	}
}

func TestDefaultDomainsIndependentOfManagedApps(t *testing.T) {
	rules := renderRules(nil, nil, false, false)
	for _, domain := range []string{"openai.com", "anthropic.com", "cursor.sh", "generativelanguage.googleapis.com"} {
		if !contains(rules, "DOMAIN-SUFFIX,"+domain+","+mihomo.AIGroupName) {
			t.Errorf("missing %s", domain)
		}
	}
	if contains(rules, "DOMAIN-SUFFIX,googleapis.com,"+mihomo.AIGroupName) {
		t.Fatal("unrelated Google API traffic routed by default")
	}
}
