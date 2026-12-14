package configstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	real := filepath.Join(home, ".proxy-box")
	before := []string{"config.json", "core.json", "subscriptions.json", "state.json"}
	stamps := map[string]fileStamp{}
	for _, name := range before {
		stamps[name] = stampFile(filepath.Join(real, name))
	}

	dir, err := os.MkdirTemp("", "proxy-box-configstore-")
	if err != nil {
		panic(err)
	}
	SetBaseDir(dir)
	code := m.Run()
	os.RemoveAll(dir)

	for _, name := range before {
		if stamps[name] != stampFile(filepath.Join(real, name)) {
			os.Stderr.WriteString("test wrote " + filepath.Join(real, name) + "\n")
			if code == 0 {
				code = 1
			}
		}
	}
	os.Exit(code)
}

type fileStamp struct {
	exists bool
	size   int64
	mod    int64
}

func sameSubscriptions(got, want []Subscription) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		g, w := got[i], want[i]
		if !g.UpdatedAt.Equal(w.UpdatedAt) {
			return false
		}
		g.UpdatedAt = w.UpdatedAt
		switch {
		case g.Usage == nil && w.Usage == nil:
		case g.Usage == nil || w.Usage == nil || *g.Usage != *w.Usage:
			return false
		}
		g.Usage = w.Usage
		if g != w {
			return false
		}
	}
	return true
}

func stampFile(path string) fileStamp {
	st, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{exists: true, size: st.Size(), mod: st.ModTime().UnixNano()}
}

func useDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	SetBaseDir(dir)
	return dir
}

func mustConfig(t *testing.T) AppConfig {
	t.Helper()
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestLoadCoreSettingsCreatesStableSecret(t *testing.T) {
	dirA := useDir(t)
	first, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if first.MixedPort != 27890 || first.ControllerPort != 27891 || first.AIDedicatedPort != 27892 || first.SpeedTestPort != 27893 {
		t.Fatalf("ports = %d %d %d %d", first.MixedPort, first.ControllerPort, first.AIDedicatedPort, first.SpeedTestPort)
	}
	if first.Mode != "rule" {
		t.Fatalf("mode = %q", first.Mode)
	}
	if first.Enabled || first.BypassCN || first.SystemProxy {
		t.Fatalf("zero flags were set: %+v", first)
	}
	if len(first.Secret) < 32 {
		t.Fatalf("secret = %q", first.Secret)
	}

	second, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if second.Secret != first.Secret {
		t.Fatalf("secret changed %q -> %q", first.Secret, second.Secret)
	}

	raw, err := os.ReadFile(filepath.Join(dirA, "core.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(first.Secret)) {
		t.Fatal("core.json does not contain the secret")
	}
	if _, err := os.Stat(filepath.Join(dirA, "subscriptions.json")); !os.IsNotExist(err) {
		t.Fatal("LoadCoreSettings created subscriptions.json")
	}
	if _, err := os.Stat(filepath.Join(dirA, "config.json")); !os.IsNotExist(err) {
		t.Fatal("LoadCoreSettings created config.json")
	}

	dirB := t.TempDir()
	SetBaseDir(dirB)
	other, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if other.Secret == first.Secret {
		t.Fatal("two new directories got the same secret")
	}
}

func TestLoadCoreSettingsFillsZeroFields(t *testing.T) {
	t.Run("partial", func(t *testing.T) {
		dir := useDir(t)
		path := filepath.Join(dir, "core.json")
		original := []byte("{\"enabled\":true,\"mixedPort\":27901,\"secret\":\"kept-secret\",\"bypassCN\":true}")
		if err := os.WriteFile(path, original, 0644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadCoreSettings()
		if err != nil {
			t.Fatal(err)
		}
		want := CoreSettings{
			Enabled:         true,
			MixedPort:       27901,
			ControllerPort:  27891,
			AIDedicatedPort: 27892,
			SpeedTestPort:   27893,
			Secret:          "kept-secret",
			Mode:            "rule",
			BypassCN:        true,
		}
		if cfg != want {
			t.Fatalf("core = %+v", cfg)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(raw, original) {
			t.Fatal("partial core.json was not rewritten")
		}
		var disk CoreSettings
		if err := json.Unmarshal(raw, &disk); err != nil {
			t.Fatal(err)
		}
		if disk != want {
			t.Fatalf("disk = %+v", disk)
		}
		again, err := LoadCoreSettings()
		if err != nil {
			t.Fatal(err)
		}
		if again != want {
			t.Fatalf("second = %+v", again)
		}
		raw2, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, raw2) {
			t.Fatal("second load rewrote core.json")
		}
	})

	t.Run("empty secret", func(t *testing.T) {
		dir := useDir(t)
		path := filepath.Join(dir, "core.json")
		original := []byte("{\"mixedPort\":27890,\"controllerPort\":27891,\"aiDedicatedPort\":27892,\"mode\":\"rule\"}")
		if err := os.WriteFile(path, original, 0644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadCoreSettings()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Secret == "" || cfg.MixedPort != 27890 || cfg.Mode != "rule" {
			t.Fatalf("core = %+v", cfg)
		}
		again, err := LoadCoreSettings()
		if err != nil {
			t.Fatal(err)
		}
		if again.Secret != cfg.Secret {
			t.Fatalf("secret changed %q -> %q", cfg.Secret, again.Secret)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(raw, []byte(cfg.Secret)) {
			t.Fatal("core.json does not contain the generated secret")
		}
	})

	t.Run("complete", func(t *testing.T) {
		dir := useDir(t)
		path := filepath.Join(dir, "core.json")
		original := []byte("{\"enabled\":true,\"mixedPort\":27901,\"controllerPort\":27891,\"aiDedicatedPort\":27892,\"speedTestPort\":27893,\"secret\":\"kept-secret\",\"mode\":\"direct\",\"bypassCN\":true,\"systemProxy\":false}")
		if err := os.WriteFile(path, original, 0644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadCoreSettings()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.MixedPort != 27901 || cfg.Mode != "direct" || cfg.Secret != "kept-secret" || !cfg.Enabled || !cfg.BypassCN || cfg.SystemProxy {
			t.Fatalf("core = %+v", cfg)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, original) {
			t.Fatalf("complete core.json was rewritten: %s", raw)
		}
	})
}

func TestConcurrentFirstLoadSharesSecret(t *testing.T) {
	useDir(t)
	const n = 8
	secrets := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cfg, err := LoadCoreSettings()
			errs[i] = err
			secrets[i] = cfg.Secret
		}(i)
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if secrets[i] == "" || secrets[i] != secrets[0] {
			t.Fatalf("secret[%d] = %q, secret[0] = %q", i, secrets[i], secrets[0])
		}
	}
}

func TestSubscriptionsRoundTripStaysOutOfCoreFile(t *testing.T) {
	dir := useDir(t)
	core, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	updated := time.Date(2026, 11, 26, 6, 7, 8, 0, time.UTC)
	subs := []Subscription{
		{
			ID:                "sub_a",
			Name:              "甲",
			URL:               "https://example.com/a?x=1&y=2",
			UserAgent:         "ua-1",
			Filter:            "vmess|香港",
			Enabled:           true,
			UpdateIntervalMin: 60,
			UpdatedAt:         updated,
			LastError:         "boom",
			NodeCount:         4,
			Usage:             &SubUsage{Upload: 1, Download: 2, Total: 3, Expire: 4},
		},
		{
			ID:                "sub-b",
			Name:              "乙",
			URL:               "https://example.com/b",
			Enabled:           false,
			UpdateIntervalMin: 0,
			NodeCount:         0,
		},
	}
	if err := SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
	if !sameSubscriptions(got, subs) {
		t.Fatalf("subscriptions = %+v", got)
	}

	again, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if again.Secret != core.Secret {
		t.Fatal("saving subscriptions changed the core secret")
	}

	core.MixedPort = 27990
	if err := SaveCoreSettings(core); err != nil {
		t.Fatal(err)
	}
	got, err = LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if !sameSubscriptions(got, subs) {
		t.Fatal("saving core settings changed subscriptions")
	}

	coreRaw, err := os.ReadFile(filepath.Join(dir, "core.json"))
	if err != nil {
		t.Fatal(err)
	}
	subRaw, err := os.ReadFile(filepath.Join(dir, "subscriptions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(coreRaw, []byte("example.com")) {
		t.Fatal("core.json contains a subscription url")
	}
	if bytes.Contains(subRaw, []byte(core.Secret)) {
		t.Fatal("subscriptions.json contains the core secret")
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); !os.IsNotExist(err) {
		t.Fatal("subscription store created config.json")
	}
}

func TestSaveNilSubscriptionsWritesEmptyArray(t *testing.T) {
	dir := useDir(t)
	if err := SaveSubscriptions(nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "subscriptions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "[]" {
		t.Fatalf("subscriptions.json = %s", raw)
	}
	got, err := LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("len = %d", len(got))
	}
}

func TestCorruptCoreFileIsLeftInPlace(t *testing.T) {
	dir := useDir(t)
	path := filepath.Join(dir, "core.json")
	if err := os.WriteFile(path, []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCoreSettings(); err == nil {
		t.Fatal("expected error")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "{" {
		t.Fatalf("core.json = %s", raw)
	}
}

func TestAppConfigStillUsesConfigJSON(t *testing.T) {
	dir := useDir(t)
	core, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	cfg := mustConfig(t)
	if !cfg.MinimizeToTray || !cfg.IsAutoOptimizeEnabled() || !cfg.IsAutoSyncEnabled() {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.IsAppEnabled("cursor") || len(cfg.EnabledAppIDs()) != 0 {
		t.Fatalf("fresh apps = %+v", cfg.ManagedApps)
	}
	cfg.CustomCursorExe = `C:\Cursor.exe`
	cfg.DelayTestURL = "http://127.0.0.1/generate_204"
	if err := SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	loaded := mustConfig(t)
	if loaded.CustomCursorExe != cfg.CustomCursorExe || loaded.DelayTestURL != cfg.DelayTestURL {
		t.Fatalf("loaded = %+v", loaded)
	}
	again, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if again.Secret != core.Secret {
		t.Fatal("SaveConfig changed the core secret")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["secret"]; ok {
		t.Fatal("config.json contains secret")
	}
	for _, gone := range []string{"preferredClient", "customClashDir", "customClashExe", "customClashMiDir", "customClashMiExe", "customV2rayNExe", "customPortOverride", "excludeRegionsRegex"} {
		if _, ok := decoded[gone]; ok {
			t.Fatalf("config.json rewrote %s", gone)
		}
	}
}

func TestManagedAppsMigrateFromState(t *testing.T) {
	dir := useDir(t)
	state := StateManifest{Targets: map[string]TargetBackupState{
		"cursor": {Managed: true},
		"codex":  {Managed: false},
		"other":  {Managed: true},
	}}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"syncUserEnv":true,"preferredClient":"clash_verge","customClashDir":"D:\\Clash","excludeRegionsRegex":"HK"}`), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := mustConfig(t)
	if !cfg.SyncUserEnv || !cfg.IsAppEnabled("cursor") || cfg.IsAppEnabled("codex") || cfg.IsAppEnabled("antigravity") || cfg.IsAppEnabled("claude_code") || cfg.IsAppEnabled("other") {
		t.Fatalf("migrated = %+v", cfg.ManagedApps)
	}
	if ids := cfg.EnabledAppIDs(); len(ids) != 1 || ids[0] != "cursor" {
		t.Fatalf("enabled = %v", ids)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	for _, gone := range []string{"preferredClient", "customClashDir", "excludeRegionsRegex", "scriptBackedUp"} {
		if strings.Contains(text, gone) {
			t.Fatalf("rewrote %s in %s", gone, text)
		}
	}
	second := mustConfig(t)
	if !second.IsAppEnabled("cursor") || second.IsAppEnabled("codex") {
		t.Fatalf("second load = %+v", second.ManagedApps)
	}
}

func TestFreshConfigDisablesEveryApp(t *testing.T) {
	dir := useDir(t)
	cfg := mustConfig(t)
	for _, id := range []string{"cursor", "antigravity", "claude_code", "codex"} {
		if cfg.IsAppEnabled(id) {
			t.Fatalf("%s enabled", id)
		}
	}
	if cfg.EnabledAppIDs() != nil {
		t.Fatalf("enabled = %v", cfg.EnabledAppIDs())
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"cursor": false`) || strings.Contains(string(raw), "preferredClient") {
		t.Fatalf("fresh file %s", raw)
	}
}

func TestEnabledAppIDsKeepStableOrder(t *testing.T) {
	cfg := AppConfig{ManagedApps: map[string]bool{
		"codex": true, "cursor": false, "antigravity": true, "claude_code": true, "extra": true,
	}}
	got := cfg.EnabledAppIDs()
	want := []string{"antigravity", "claude_code", "codex"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v", got)
	}
	if cfg.IsAppEnabled("cursor") || !cfg.IsAppEnabled("codex") || cfg.IsAppEnabled("extra") {
		t.Fatal(cfg.ManagedApps)
	}
}

func TestOldStateDropsScriptBackupFlag(t *testing.T) {
	dir := useDir(t)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"scriptBackedUp":true,"targets":{}}`), 0644); err != nil {
		t.Fatal(err)
	}
	st := LoadState()
	if err := SaveState(st); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "scriptBackedUp") {
		t.Fatalf("state rewrote scriptBackedUp: %s", raw)
	}
}

func TestNewSubscriptionIDCharset(t *testing.T) {
	seen := map[string]struct{}{}
	for i := 0; i < 64; i++ {
		id, err := NewSubscriptionID()
		if err != nil {
			t.Fatal(err)
		}
		if len(id) < 8 {
			t.Fatalf("id %q is short", id)
		}
		for _, r := range id {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			default:
				t.Fatalf("id %q has %q", id, r)
			}
		}
		if _, ok := seen[id]; ok {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = struct{}{}
	}
}

func TestConcurrentSavesKeepBothFiles(t *testing.T) {
	dir := useDir(t)
	settings := CoreSettings{
		Enabled:         true,
		MixedPort:       27890,
		ControllerPort:  27891,
		AIDedicatedPort: 27892,
		SpeedTestPort:   27893,
		Secret:          "fixed-secret",
		Mode:            "global",
		BypassCN:        true,
	}
	subs := []Subscription{{
		ID:      "sub_1",
		Name:    "n",
		URL:     "https://example.com/s",
		Enabled: true,
	}}
	var wg sync.WaitGroup
	errCh := make(chan error, 40)
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := SaveCoreSettings(settings); err != nil {
				errCh <- err
			}
		}()
		go func() {
			defer wg.Done()
			if err := SaveSubscriptions(subs); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	gotCore, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if gotCore != settings {
		t.Fatalf("core = %+v", gotCore)
	}
	gotSubs, err := LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(gotSubs) != 1 || gotSubs[0] != subs[0] {
		t.Fatalf("subs = %+v", gotSubs)
	}
	if _, err := os.Stat(filepath.Join(dir, "core.json")); err != nil {
		t.Fatal(err)
	}
}

func TestCorruptConfigIsNotOverwritten(t *testing.T) {
	dir := useDir(t)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(); !errors.Is(err, ErrConfigCorrupt) {
		t.Fatalf("load err = %v", err)
	}
	if err := UpdateConfig(func(cfg *AppConfig) error {
		cfg.CustomCursorExe = "nope"
		return nil
	}); !errors.Is(err, ErrConfigCorrupt) {
		t.Fatalf("update err = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "{" {
		t.Fatalf("config.json = %s", raw)
	}
	if err := SaveConfig(AppConfig{CustomCursorExe: `C:\ok.exe`}); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	if string(bak) != "{" {
		t.Fatalf("bak = %s", bak)
	}
	cfg := mustConfig(t)
	if cfg.CustomCursorExe != `C:\ok.exe` {
		t.Fatalf("saved = %+v", cfg)
	}
}

func TestLockedConfigKeepsLastGoodAndRefusesUpdate(t *testing.T) {
	dir := useDir(t)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"customCursorExe":"keep","minimizeToTray":true}`), 0644); err != nil {
		t.Fatal(err)
	}
	if cfg := mustConfig(t); cfg.CustomCursorExe != "keep" {
		t.Fatalf("prime = %+v", cfg)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prev := readConfigBytes
	readConfigBytes = func(string) ([]byte, error) {
		return nil, errors.New("locked")
	}
	t.Cleanup(func() { readConfigBytes = prev })
	cfg, err := LoadConfig()
	if !errors.Is(err, ErrConfigUnreadable) {
		t.Fatalf("load err = %v", err)
	}
	if cfg.CustomCursorExe != "keep" {
		t.Fatalf("last good = %+v", cfg)
	}
	if err := UpdateConfig(func(c *AppConfig) error {
		c.CustomCursorExe = "nope"
		return nil
	}); !errors.Is(err, ErrConfigUnreadable) {
		t.Fatalf("update err = %v", err)
	}
	if err := SaveConfig(AppConfig{CustomCursorExe: "nope"}); !errors.Is(err, ErrConfigUnreadable) {
		t.Fatalf("save err = %v", err)
	}
	readConfigBytes = prev
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(original) {
		t.Fatalf("config.json = %s", raw)
	}
}

func TestUpdateConfigConcurrentFieldsBothStick(t *testing.T) {
	useDir(t)
	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	for i := 0; i < 30; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := UpdateConfig(func(c *AppConfig) error {
				c.CustomCursorExe = "cursor"
				return nil
			}); err != nil {
				errCh <- err
			}
		}()
		go func() {
			defer wg.Done()
			if err := UpdateConfig(func(c *AppConfig) error {
				c.DelayTestURL = "http://127.0.0.1/g"
				return nil
			}); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	cfg := mustConfig(t)
	if cfg.CustomCursorExe != "cursor" || cfg.DelayTestURL != "http://127.0.0.1/g" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLegacyAppSettingsKeepAIAndLaunchOverrides(t *testing.T) {
	dir := useDir(t)
	body := []byte(`{"autoOptimizeNode":false,"nodeSelectionMode":"manual","manualNodeName":"JP","customCodexExe":"custom","aiRouting":{"cooldownMinutes":0}}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	c := mustConfig(t)
	ai, on, manual := c.Selection(false)
	want := DefaultSelectionPolicy()
	want.CooldownMinutes = 0
	if ai != want || on || !manual || c.CustomCodexExe != "custom" {
		t.Fatalf("legacy selection lost: %+v", c)
	}
	d, on, manual := c.Selection(true)
	if d != DefaultSelectionPolicy() || !on || manual {
		t.Fatalf("unexpected daily state %+v", c)
	}
}
