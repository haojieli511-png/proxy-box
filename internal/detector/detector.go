package detector

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/configurator"
	"proxy-box/internal/mihomo"
)

type ProxyClientInfo struct {
	ID                  string `json:"id"`   // "builtin"
	Name                string `json:"name"` // "内置内核"
	Installed           bool   `json:"installed"`
	Running             bool   `json:"running"`
	CoreRunning         bool   `json:"coreRunning"`
	ConfigDir           string `json:"configDir"`
	ExePath             string `json:"exePath"`
	ProxyHost           string `json:"proxyHost"`
	MainPort            int    `json:"mainPort"`
	DedicatedPort       int    `json:"dedicatedPort,omitempty"`
	DedicatedPortActive bool   `json:"dedicatedPortActive"`
	MixedPort           int    `json:"mixedPort"`
	PortReachable       bool   `json:"portReachable"`
	HTTPVerified        bool   `json:"httpVerified"`
	TunEnabled          bool   `json:"tunEnabled"`
	SysProxyEnabled     bool   `json:"sysProxyEnabled"`
	ActiveProfileUID    string `json:"activeProfileUid,omitempty"`
	ActiveProfileName   string `json:"activeProfileName"`
	ExternalController  string `json:"externalController,omitempty"`
	Secret              string `json:"-"`
	ControllerReachable bool   `json:"controllerReachable"`
	IsolatedGroup       bool   `json:"isolatedGroup"`
	ActiveGroup         string `json:"activeGroup,omitempty"`
	ActiveNode          string `json:"activeNode,omitempty"`
	ActiveNodeDelayMs   int    `json:"activeNodeDelayMs,omitempty"`
	ActiveNodeCompliant bool   `json:"activeNodeCompliant"`
	ExternalGroup       string `json:"externalGroup,omitempty"`
	ExternalNode        string `json:"externalNode,omitempty"`
	ProxyURL            string `json:"proxyUrl"`
	RuleSupportMode     string `json:"ruleSupportMode"` // "verge_auto", "clashmi_override", "v2rayn_clipboard"
	RuleInjected        bool   `json:"ruleInjected"`
	RuleActiveInRuntime bool   `json:"ruleActiveInRuntime"`
	ModeHint            string `json:"modeHint,omitempty"`
	ConfigModUnix       int64  `json:"configModUnix,omitempty"`
}

type AppTargetInfo struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Installed             bool   `json:"installed"`
	Running               bool   `json:"running"`
	HelperRunning         bool   `json:"helperRunning"`
	ExePath               string `json:"exePath"`
	SettingsPath          string `json:"settingsPath"`
	ProxyConfigured       bool   `json:"proxyConfigured"`
	ProxyMatchesClash     bool   `json:"proxyMatchesClash"`
	CurrentProxy          string `json:"currentProxy"`
	Http2Disabled         bool   `json:"http2Disabled"`
	TerminalEnvConfigured bool   `json:"terminalEnvConfigured"`
	ManagedByBox          bool   `json:"managedByBox"`
	EnabledByUser         bool   `json:"enabledByUser"`
	ShortcutExists        bool   `json:"shortcutExists"`
	StatusText            string `json:"statusText"`
}

type SystemSnapshot struct {
	ActiveClient ProxyClientInfo       `json:"activeClient"`
	Targets      []AppTargetInfo       `json:"targets"`
	UserEnvProxy string                `json:"userEnvProxy"`
	AppConfig    configstore.AppConfig `json:"appConfig"`
	CheckedAt    string                `json:"checkedAt"`
}

// procInstance is one process. Several mihomo.exe processes share an exe name and must not share a path or port list.
type procInstance struct {
	PID   uint32
	Path  string
	Ports []int
}

type procDetail struct {
	Path      string
	PIDs      []uint32
	Ports     []int
	Instances []procInstance
}

func controllerClient(c ProxyClientInfo) *mihomo.Client {
	mc := mihomo.NewClient(c.ExternalController, c.Secret)
	cfg, _ := configstore.LoadConfig()
	mc.SetDelayTestURL(cfg.DelayTestURL)
	return mc
}

// OptimizeClientNode ranks eligible nodes on the builtin 🤖 AI-IDE group.
func OptimizeClientNode(c ProxyClientInfo) (*mihomo.OptimizeResult, error) {
	if !c.Running {
		return nil, fmt.Errorf("内置内核未运行，无法优选节点")
	}
	mc := controllerClient(c)
	if !mc.Available() {
		return nil, fmt.Errorf("未能连接到 %s 内核控制接口，请确认内核已运行", c.Name)
	}
	return mc.OptimizeBestNode()
}

// ListClientNodes returns selectable nodes in the builtin 🤖 AI-IDE group.
func ListClientNodes(c ProxyClientInfo, runDelayTest bool) (*mihomo.NodeListResult, error) {
	if !c.Running {
		return nil, fmt.Errorf("内置内核未运行")
	}
	mc := controllerClient(c)
	if !mc.Available() {
		return nil, fmt.Errorf("未能连接到 %s 内核控制接口，请确认内核已运行", c.Name)
	}
	return mc.ListAINodes(runDelayTest)
}

// SelectClientNode switches the builtin 🤖 AI-IDE group to targetNode.
func SelectClientNode(c ProxyClientInfo, targetNode string) (*mihomo.LiveNodeStatus, error) {
	if !c.Running {
		return nil, fmt.Errorf("内置内核未运行")
	}
	mc := controllerClient(c)
	if !mc.Available() {
		return nil, fmt.Errorf("未能连接到 %s 内核控制接口", c.Name)
	}
	return mc.SelectAINode(targetNode)
}

// FastConfigStamp watches Proxy Box's own config, core, and provider files.
func FastConfigStamp() string {
	var files []string
	if base, err := configstore.BaseDir(); err == nil {
		files = append(files,
			filepath.Join(base, "config.json"),
			filepath.Join(base, "core.json"),
			filepath.Join(base, "subscriptions.json"),
		)
	}
	coreDir := proxyBoxCoreDir()
	files = append(files, filepath.Join(coreDir, "config.yaml"))

	var b strings.Builder
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			fmt.Fprintf(&b, "%s\t%d\t%d\n", f, st.ModTime().UnixNano(), st.Size())
		}
	}
	stampProvidersDir(&b, filepath.Join(coreDir, "providers"))
	return b.String()
}

func runningExe(procs map[string]*procDetail, names []string) (bool, string) {
	var running bool
	var path string
	if procs == nil {
		return false, ""
	}
	for _, name := range names {
		d := procs[strings.ToLower(name)]
		if d == nil {
			continue
		}
		running = true
		if path == "" && d.Path != "" {
			path = d.Path
		}
	}
	return running, path
}

func processPresent(procs map[string]*procDetail, names []string) bool {
	running, _ := runningExe(procs, names)
	return running
}

// noteProcess stores this PID's path and ports under the exe name without merging them into another PID.
func noteProcess(result map[string]*procDetail, exeName string, pid uint32, path string, ports []int) {
	exeName = strings.ToLower(strings.TrimSpace(exeName))
	if exeName == "" {
		return
	}
	d, ok := result[exeName]
	if !ok {
		d = &procDetail{}
		result[exeName] = d
	}
	owned := append([]int(nil), ports...)
	d.Instances = append(d.Instances, procInstance{PID: pid, Path: path, Ports: owned})
	d.PIDs = append(d.PIDs, pid)
	if d.Path == "" {
		d.Path = path
	}
	for _, p := range owned {
		if !containsInt(d.Ports, p) {
			d.Ports = append(d.Ports, p)
		}
	}
}

// isHTTPProxyPort verifies in <5ms on loopback whether host:port speaks HTTP Proxy protocol.
func isHTTPProxyPort(host string, port int) (reachable bool, speaksHTTP bool) {
	if port <= 0 || port > 65535 {
		return false, false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, port), 260*time.Millisecond)
	if err != nil {
		return false, false
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(220 * time.Millisecond))
	probe := "GET / HTTP/1.1\r\n\r\n"
	if _, err := conn.Write([]byte(probe)); err != nil {
		return true, false
	}
	buf := make([]byte, 16)
	n, _ := conn.Read(buf)
	if n >= 5 && bytes.HasPrefix(buf[:n], []byte("HTTP/")) {
		return true, true
	}
	return true, false
}

func DetectAll() SystemSnapshot {
	cfg, _ := configstore.LoadConfig()
	st := configstore.LoadState()
	procs := snapshotProcessesAndPorts()
	active := detectBuiltin(procs)
	targets := []AppTargetInfo{
		detectCursor(cfg, st, procs, active.ProxyURL),
		detectAntigravity(cfg, st, procs, active.ProxyURL),
		detectClaudeCode(cfg, st, procs, active.ProxyURL),
		detectCodex(cfg, st, procs, active.ProxyURL),
	}
	return SystemSnapshot{
		ActiveClient: active,
		Targets:      targets,
		UserEnvProxy: readUserEnvProxy(),
		AppConfig:    cfg,
		CheckedAt:    time.Now().Format("15:04:05"),
	}
}

func detectCursor(cfg configstore.AppConfig, st configstore.StateManifest, procs map[string]*procDetail, activeProxyURL string) AppTargetInfo {
	t := AppTargetInfo{
		ID:           "cursor",
		Name:         "Cursor IDE",
		SettingsPath: configurator.CursorSettingsPath(),
	}

	t.Running, t.ExePath = runningExe(procs, cursorProcessNames())
	if cfg.CustomCursorExe != "" && fileExists(cfg.CustomCursorExe) {
		t.ExePath = cfg.CustomCursorExe
	} else if t.ExePath == "" {
		t.ExePath = locateApp("cursor")
	}
	t.Installed = t.ExePath != "" || fileExists(t.SettingsPath)
	t.ShortcutExists = desktopShortcutExists("Cursor (免TUN代理).lnk")

	if tb, ok := st.Targets["cursor"]; ok && tb.Managed {
		t.ManagedByBox = true
	}

	if m, existed, err := configurator.ReadJSONMap(t.SettingsPath); err == nil && existed {
		if raw, ok := m["http.proxy"]; ok {
			_ = json.Unmarshal(raw, &t.CurrentProxy)
		}
		if raw, ok := m["cursor.general.disableHttp2"]; ok {
			_ = json.Unmarshal(raw, &t.Http2Disabled)
		}
		if rawEnv, ok := m["terminal.integrated.env.windows"]; ok {
			var envMap map[string]string
			if json.Unmarshal(rawEnv, &envMap) == nil && envMap["HTTP_PROXY"] != "" {
				t.TerminalEnvConfigured = true
			}
		}
	}

	t.ProxyConfigured = t.CurrentProxy != "" && t.Http2Disabled
	t.ProxyMatchesClash = strings.EqualFold(strings.TrimRight(t.CurrentProxy, "/"), strings.TrimRight(activeProxyURL, "/")) && t.Http2Disabled

	switch {
	case t.ProxyMatchesClash:
		t.StatusText = "已就绪（HTTP/1.1 + 端口匹配）"
	case t.CurrentProxy != "" && !t.Http2Disabled:
		t.StatusText = "未禁用 HTTP/2（会导致直连漏流）"
	case t.CurrentProxy != "" && !t.ProxyMatchesClash:
		t.StatusText = "代理端口与当前客户端不一致"
	default:
		t.StatusText = "未配置免 TUN 代理"
	}
	noteUserSwitch(cfg, &t)
	return t
}

func detectAntigravity(cfg configstore.AppConfig, st configstore.StateManifest, procs map[string]*procDetail, activeProxyURL string) AppTargetInfo {
	t := AppTargetInfo{
		ID:           "antigravity",
		Name:         "Google Antigravity",
		SettingsPath: configurator.AntigravitySettingsPath(),
	}

	t.Running, t.ExePath = runningExe(procs, antigravityProcessNames())
	t.HelperRunning = processPresent(procs, antigravityHelperNames())

	if cfg.CustomAntigravityExe != "" && fileExists(cfg.CustomAntigravityExe) {
		t.ExePath = cfg.CustomAntigravityExe
	} else if t.ExePath == "" {
		t.ExePath = locateApp("antigravity")
	}
	t.Installed = t.ExePath != "" || dirExists(filepath.Dir(t.SettingsPath))
	t.ShortcutExists = desktopShortcutExists("Antigravity (免TUN代理).lnk")

	if tb, ok := st.Targets["antigravity"]; ok && tb.Managed {
		t.ManagedByBox = true
	}

	if m, existed, err := configurator.ReadJSONMap(t.SettingsPath); err == nil && existed {
		if raw, ok := m["http.proxy"]; ok {
			_ = json.Unmarshal(raw, &t.CurrentProxy)
		}
		if rawEnv, ok := m["terminal.integrated.env.windows"]; ok {
			var envMap map[string]string
			if json.Unmarshal(rawEnv, &envMap) == nil && envMap["HTTP_PROXY"] != "" {
				t.TerminalEnvConfigured = true
			}
		}
	}

	t.ProxyConfigured = t.CurrentProxy != "" && t.TerminalEnvConfigured
	t.ProxyMatchesClash = strings.EqualFold(strings.TrimRight(t.CurrentProxy, "/"), strings.TrimRight(activeProxyURL, "/")) && t.TerminalEnvConfigured

	switch {
	case t.ProxyMatchesClash:
		t.StatusText = "已配置（推荐通过下方代理启动器唤起）"
	case t.CurrentProxy != "":
		t.StatusText = "代理端口与当前客户端不一致"
	default:
		t.StatusText = "未配置免 TUN 代理"
	}
	noteUserSwitch(cfg, &t)
	return t
}

func detectClaudeCode(cfg configstore.AppConfig, st configstore.StateManifest, procs map[string]*procDetail, activeProxyURL string) AppTargetInfo {
	t := AppTargetInfo{
		ID:           "claude_code",
		Name:         "Claude Code CLI",
		SettingsPath: configurator.ClaudeCodeSettingsPath(),
	}

	t.Running, t.ExePath = runningExe(procs, claudeProcessNames())
	if t.ExePath == "" {
		t.ExePath = locateApp("claude")
	}
	home, _ := os.UserHomeDir()
	t.Installed = t.ExePath != "" || dirExists(filepath.Join(home, ".claude")) || fileExists(t.SettingsPath)

	if tb, ok := st.Targets["claude_code"]; ok && tb.Managed {
		t.ManagedByBox = true
	}

	if m, existed, err := configurator.ReadJSONMap(t.SettingsPath); err == nil && existed {
		if rawEnv, ok := m["env"]; ok {
			var envMap map[string]string
			if json.Unmarshal(rawEnv, &envMap) == nil {
				if envMap["HTTPS_PROXY"] != "" {
					t.CurrentProxy = envMap["HTTPS_PROXY"]
				} else if envMap["HTTP_PROXY"] != "" {
					t.CurrentProxy = envMap["HTTP_PROXY"]
				}
				t.TerminalEnvConfigured = t.CurrentProxy != ""
			}
		}
	}

	t.ProxyConfigured = t.CurrentProxy != ""
	t.ProxyMatchesClash = strings.EqualFold(strings.TrimRight(t.CurrentProxy, "/"), strings.TrimRight(activeProxyURL, "/"))

	switch {
	case t.ProxyMatchesClash:
		t.StatusText = "已就绪（环境变量自动生效）"
	case t.CurrentProxy != "":
		t.StatusText = "代理端口与当前客户端不一致"
	default:
		t.StatusText = "未配置 ~/.claude/settings.json"
	}
	noteUserSwitch(cfg, &t)
	return t
}

func detectCodex(cfg configstore.AppConfig, st configstore.StateManifest, procs map[string]*procDetail, activeProxyURL string) AppTargetInfo {
	t := AppTargetInfo{
		ID:           "codex",
		Name:         "OpenAI Codex",
		SettingsPath: configurator.CodexEnvPath(),
	}

	t.Running, t.ExePath = runningExe(procs, codexProcessNames())
	if cfg.CustomCodexExe != "" && fileExists(cfg.CustomCodexExe) {
		t.ExePath = cfg.CustomCodexExe
	} else if t.ExePath == "" {
		t.ExePath = locateApp("codex")
	}

	home, _ := os.UserHomeDir()
	t.Installed = t.ExePath != "" || dirExists(filepath.Join(home, ".codex")) || fileExists(t.SettingsPath)
	t.ShortcutExists = desktopShortcutExists("Codex (免TUN代理).lnk")

	if tb, ok := st.Targets["codex"]; ok && tb.Managed {
		t.ManagedByBox = true
	}

	if envMap, existed, err := configurator.ReadEnvFile(t.SettingsPath); err == nil && existed {
		if envMap["HTTPS_PROXY"] != "" {
			t.CurrentProxy = envMap["HTTPS_PROXY"]
		} else if envMap["HTTP_PROXY"] != "" {
			t.CurrentProxy = envMap["HTTP_PROXY"]
		}
		t.TerminalEnvConfigured = t.CurrentProxy != ""
	}
	if t.CurrentProxy == "" {
		managed := configurator.ReadManagedEnv(t.SettingsPath)
		if managed["HTTPS_PROXY"] != "" {
			t.CurrentProxy = managed["HTTPS_PROXY"]
		} else if managed["HTTP_PROXY"] != "" {
			t.CurrentProxy = managed["HTTP_PROXY"]
		}
		if t.CurrentProxy != "" {
			t.TerminalEnvConfigured = true
		}
	}

	t.ProxyConfigured = t.CurrentProxy != ""
	t.ProxyMatchesClash = strings.EqualFold(strings.TrimRight(t.CurrentProxy, "/"), strings.TrimRight(activeProxyURL, "/"))

	switch {
	case t.ProxyMatchesClash:
		t.StatusText = "已就绪（~/.codex/.env 环境变量已同步）"
	case t.CurrentProxy != "":
		t.StatusText = "代理端口与当前客户端不一致"
	default:
		t.StatusText = "未配置 ~/.codex/.env"
	}
	noteUserSwitch(cfg, &t)
	return t
}

func noteUserSwitch(cfg configstore.AppConfig, t *AppTargetInfo) {
	t.EnabledByUser = cfg.IsAppEnabled(t.ID)
	if !t.EnabledByUser {
		t.StatusText = "未托管，保持默认设置"
	}
}

func desktopShortcutExists(shortcutName string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return fileExists(filepath.Join(home, "Desktop", shortcutName))
}

func containsInt(slice []int, target int) bool {
	for _, v := range slice {
		if v == target {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
