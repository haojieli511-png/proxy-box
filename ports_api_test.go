package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

type portCore struct {
	*fakeCore
	reject int
	starts int
}

func (c *portCore) Start(_ context.Context, _ string, p core.ConfigParams, _ []core.ProviderSpec) (core.Status, error) {
	c.starts++
	if p.MixedPort == c.reject {
		return core.Status{}, errors.New("端口启动失败")
	}
	c.ports = core.Ports{Mixed: p.MixedPort, Controller: p.ControllerPort, AIDedicated: p.AIDedicatedPort, SpeedTest: p.SpeedTestPort}
	c.running = true
	c.started = p
	return c.Status(), nil
}

func unusedPorts(t *testing.T) core.Ports {
	t.Helper()
	var p core.Ports
	for _, dest := range []*int{&p.Mixed, &p.Controller, &p.AIDedicated, &p.SpeedTest} {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		*dest = l.Addr().(*net.TCPAddr).Port
	}
	return p
}

func TestPortChangesPersistWithoutStarting(t *testing.T) {
	useTempConfig(t)
	f := &fakeCore{}
	rt := &appRuntime{core: f}
	before, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	p := unusedPorts(t)
	rec := postJSON(rt.handleCorePorts, fmt.Sprintf(`{"mixedPort":%d,"controllerPort":%d,"aiDedicatedPort":%d,"speedTestPort":%d}`, p.Mixed, p.Controller, p.AIDedicated, p.SpeedTest))
	after, err := configstore.LoadCoreSettings()
	if err != nil || rec.Code != 200 || strings.Contains(rec.Body.String(), before.Secret) || f.running || after.Enabled || !after.FixedPorts || after.Secret != before.Secret {
		t.Fatalf("status=%d running=%v enabled=%v fixed=%v err=%v", rec.Code, f.running, after.Enabled, after.FixedPorts, err)
	}
	got, err := core.AllocatePorts(rt.coreParams(after))
	if err != nil || got != p {
		t.Fatalf("ports=%+v err=%v", got, err)
	}
	bad := p
	bad.Controller = bad.Mixed
	if rt.changePorts(t.Context(), bad) == nil {
		t.Fatal("accepted duplicate")
	}
	bad.Mixed = 65536
	if rt.changePorts(t.Context(), bad) == nil {
		t.Fatal("accepted invalid port")
	}
	if saved, err := configstore.LoadCoreSettings(); err != nil || saved != after {
		t.Fatal("invalid settings saved")
	}
}

func TestRunningPortChangeAndRecovery(t *testing.T) {
	useTempConfig(t)
	p := unusedPorts(t)
	f := &portCore{fakeCore: &fakeCore{running: true, mode: core.ModeRule, ports: p}}
	var restored, proxyPort int
	rt := &appRuntime{core: f, coreDir: t.TempDir(), proxyURLs: func() []string { return nil },
		ensureBinary: func(context.Context, string, []string, core.ProgressFunc) (string, error) { return "test", nil },
		restore:      func() error { restored++; return nil },
		setProxy:     func(_ string, port int, _ string) error { proxyPort = port; return nil },
	}
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		setPorts(s, p)
		s.SystemProxy = true
		s.Enabled = true
		s.TunEnabled = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Swapping roles must not report that our own ports are occupied.
	next := core.Ports{Mixed: p.AIDedicated, AIDedicated: p.Mixed, Controller: p.SpeedTest, SpeedTest: p.Controller}
	if err := rt.changePorts(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	if f.starts != 1 || !f.running || f.ports != next || proxyPort != next.Mixed || restored != 1 || !f.started.TunEnabled || !f.started.FixedPorts {
		t.Fatal("port change not applied")
	}
	if err := rt.changePorts(t.Context(), next); err != nil || f.starts != 1 {
		t.Fatal("unchanged ports restarted core")
	}
	f.reject = p.Mixed
	if err := rt.changePorts(t.Context(), p); err == nil || !strings.Contains(err.Error(), "已恢复") {
		t.Fatalf("rollback %v", err)
	}
	saved, err := configstore.LoadCoreSettings()
	if err != nil || !f.running || f.starts != 3 || f.ports != next || saved.MixedPort != next.Mixed || proxyPort != next.Mixed || !saved.SystemProxy || !saved.TunEnabled || !rt.proxyActive.Load() {
		t.Fatal("failed to restore old configuration")
	}
}

func TestPortConflictDoesNotStopRunningCore(t *testing.T) {
	useTempConfig(t)
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	f := &fakeCore{running: true, ports: core.Ports{Mixed: 1, Controller: 2, AIDedicated: 3, SpeedTest: 4}}
	rt := &appRuntime{core: f}
	for protocol, port := range map[string]int{"TCP": tcp.Addr().(*net.TCPAddr).Port, "UDP": udp.LocalAddr().(*net.UDPAddr).Port} {
		p := f.ports
		p.Mixed = port
		if err := rt.changePorts(t.Context(), p); err == nil || !strings.Contains(err.Error(), protocol) || !f.running {
			t.Fatalf("expected %s conflict before Stop, got %v", protocol, err)
		}
	}
}
