package detector

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"proxy-box/internal/configstore"
)

func TestAssembleBuiltinDetectsPrivilegedTunMihomo(t *testing.T) {
	configstore.SetBaseDir(t.TempDir())
	t.Cleanup(func() { configstore.SetBaseDir("") })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tun-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"version":"v1.19.34"}`))
		case "/proxies":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"proxies":{"PROXY":{"type":"Selector","now":"SG-01","all":["SG-01"]},"🤖 AI-IDE":{"type":"Selector","now":"US-01","all":["US-01"]},"SG-01":{"type":"Shadowsocks"},"US-01":{"type":"Shadowsocks"}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctrlPort := srv.Listener.Addr().(*net.TCPAddr).Port
	// Simulate mihomo running under SYSTEM/root where ExePath cannot be queried.
	procs := map[string]*procDetail{
		mihomoProcessKey(): {
			Instances: []procInstance{
				{PID: 4242, Path: ""},
			},
		},
	}
	settings := configstore.CoreSettings{
		MixedPort:       27890,
		ControllerPort:  ctrlPort,
		AIDedicatedPort: 27892,
		Secret:          "tun-secret",
		TunEnabled:      true,
	}
	doc := builtinYAML{
		MixedPort:          27890,
		ExternalController: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:             "tun-secret",
	}
	info := assembleBuiltin(procs, []string{`C:\missing\mihomo.exe`}, settings, doc, func(string, int) (bool, bool) {
		return true, true
	})
	if !info.Running || !info.CoreRunning {
		t.Fatalf("expected running builtin under TUN, got %+v", info)
	}
	if !info.TunEnabled || !info.ControllerReachable {
		t.Fatalf("expected tunEnabled & controllerReachable, got %+v", info)
	}

	// Wrong secret must NOT falsely mark builtin running.
	badDoc := doc
	badDoc.Secret = "wrong-secret"
	badSettings := settings
	badSettings.Secret = "wrong-secret"
	bad := assembleBuiltin(procs, []string{`C:\missing\mihomo.exe`}, badSettings, badDoc, func(string, int) (bool, bool) {
		return true, true
	})
	if bad.Running || bad.CoreRunning {
		t.Fatalf("wrong secret should not detect running builtin: %+v", bad)
	}
}
