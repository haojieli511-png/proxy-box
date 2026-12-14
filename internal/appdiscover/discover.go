// Package appdiscover groups running processes into applications.
package appdiscover

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
)

var idRe = regexp.MustCompile(`[^a-z0-9_-]+`)
var winAppVer = regexp.MustCompile(`(?i)^app-\d+(?:\.\d+)*$`)

// RawProcess is one live process before grouping.
type RawProcess struct {
	PID  int
	Name string
	Path string
}

// DiscoveredApp is one application row.
type DiscoveredApp struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ExeName      string `json:"exeName"`
	ExePath      string `json:"exePath"`
	AppRoot      string `json:"appRoot"`
	MatchMode    string `json:"matchMode"`
	ProcessCount int    `json:"processCount"`
	Running      bool   `json:"running"`
	BuiltinID    string `json:"builtinId,omitempty"`
}

// Aggregate groups processes for goos. goos is windows, darwin, or linux.
func Aggregate(goos string, procs []RawProcess) []DiscoveredApp {
	type bucket struct {
		app DiscoveredApp
	}
	order := []string{}
	groups := map[string]*bucket{}
	for _, proc := range procs {
		path := strings.TrimSpace(proc.Path)
		name := strings.TrimSpace(proc.Name)
		if name == "" && path != "" {
			name = filepath.Base(path)
		}
		if name == "" || dropped(goos, name, path) {
			continue
		}
		root, mode := classify(goos, path)
		exe := name
		if path != "" {
			exe = filepath.Base(path)
		}
		key := mode + "\x00" + strings.ToLower(root)
		if mode == "name" {
			key = "name\x00" + strings.ToLower(exe)
		}
		got := groups[key]
		if got == nil {
			id := stableID(exe, root, mode)
			got = &bucket{app: DiscoveredApp{
				ID:        id,
				Name:      displayName(exe),
				ExeName:   exe,
				ExePath:   path,
				AppRoot:   root,
				MatchMode: mode,
				Running:   true,
				BuiltinID: builtinID(goos, exe),
			}}
			groups[key] = got
			order = append(order, key)
		}
		got.app.ProcessCount++
		if got.app.ExePath == "" {
			got.app.ExePath = path
		}
	}
	out := make([]DiscoveredApp, 0, len(order))
	for _, key := range order {
		out = append(out, groups[key].app)
	}
	sort.Slice(out, func(i, j int) bool {
		ni := strings.ToLower(out[i].Name)
		nj := strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// FromPath classifies one executable the user picked.
func FromPath(goos, exePath string) (DiscoveredApp, error) {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return DiscoveredApp{}, errors.New("路径为空")
	}
	name := filepath.Base(exePath)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return DiscoveredApp{}, errors.New("不是可执行文件")
	}
	apps := Aggregate(goos, []RawProcess{{Name: name, Path: exePath}})
	if len(apps) == 0 {
		return DiscoveredApp{}, errors.New("这个文件不能加入应用分流")
	}
	apps[0].Running = false
	apps[0].ProcessCount = 0
	return apps[0], nil
}

// Merge keeps saved routes that are not running and overlays saved policy fields.
func Merge(running []DiscoveredApp, saved []configstore.AppRouteRule) []DiscoveredApp {
	byID := map[string]int{}
	byDir := map[string]int{}
	out := append([]DiscoveredApp(nil), running...)
	for i := range out {
		byID[out[i].ID] = i
		if out[i].MatchMode == "dir" && out[i].AppRoot != "" {
			byDir[stableID("", out[i].AppRoot, "dir")] = i
		}
	}
	for _, rule := range saved {
		idx, ok := byID[rule.ID]
		if !ok && rule.MatchMode == "dir" && rule.AppRoot != "" {
			// Older IDs were derived from whichever process was scanned first.
			idx, ok = byDir[stableID("", rule.AppRoot, "dir")]
			if ok {
				out[idx].ID = rule.ID
			}
		}
		if ok {
			if rule.Name != "" {
				out[idx].Name = rule.Name
			}
			if rule.ExeName != "" {
				out[idx].ExeName = rule.ExeName
			}
			if rule.AppRoot != "" {
				out[idx].AppRoot = rule.AppRoot
			}
			if rule.MatchMode != "" {
				out[idx].MatchMode = rule.MatchMode
			}
			continue
		}
		out = append(out, DiscoveredApp{
			ID:        rule.ID,
			Name:      rule.Name,
			ExeName:   rule.ExeName,
			AppRoot:   rule.AppRoot,
			MatchMode: rule.MatchMode,
			Running:   false,
			BuiltinID: builtinID(runtime.GOOS, rule.ExeName),
		})
	}
	return out
}

func dropped(goos, name, path string) bool {
	base := strings.ToLower(strings.TrimSpace(name))
	lowPath := strings.ToLower(filepath.ToSlash(strings.TrimSpace(path)))
	if base == "" || strings.HasPrefix(base, "[") {
		return true
	}
	if strings.HasPrefix(base, "proxybox") || base == "mihomo" || base == "mihomo.exe" || base == "proxy-box" {
		return true
	}
	if strings.Contains(lowPath, "/proxybox.app/") || strings.Contains(lowPath, "proxybox.app/") {
		return true
	}
	switch goos {
	case "windows":
		return windowsDropped(base, lowPath)
	case "darwin":
		if lowPath == "" {
			return true
		}
		return strings.HasPrefix(lowPath, "/system/") ||
			strings.HasPrefix(lowPath, "/usr/libexec/") ||
			strings.HasPrefix(lowPath, "/sbin/") ||
			strings.HasPrefix(lowPath, "/library/apple/")
	default:
		if lowPath == "" {
			return true
		}
		if strings.HasPrefix(lowPath, "/usr/lib/") ||
			strings.HasPrefix(lowPath, "/lib/") ||
			strings.HasPrefix(lowPath, "/sbin/") ||
			strings.HasPrefix(lowPath, "/usr/sbin/") ||
			strings.Contains(base, "systemd") ||
			base == "dbus" || base == "dbus-daemon" || base == "xorg" {
			return true
		}
		return false
	}
}

func windowsDropped(base, lowPath string) bool {
	// Kernel and protected SYSTEM processes return an empty image path to normal users.
	if lowPath == "" {
		return true
	}
	switch base {
	case "system", "secure system", "registry", "memory compression",
		"smss.exe", "csrss.exe", "wininit.exe", "services.exe", "winlogon.exe", "lsass.exe",
		"fontdrvhost.exe", "svchost.exe", "dwm.exe", "conhost.exe", "openconsole.exe",
		"sihost.exe", "taskhostw.exe", "ctfmon.exe", "audiodg.exe", "spoolsv.exe",
		"dllhost.exe", "wmiprvse.exe", "runtimebroker.exe", "searchhost.exe", "searchapp.exe",
		"searchindexer.exe", "explorer.exe", "shellexperiencehost.exe", "startmenuexperiencehost.exe",
		"textinputhost.exe", "applicationframehost.exe", "backgroundtaskhost.exe",
		"lockapp.exe", "widgets.exe", "widgetservice.exe", "phoneexperiencehost.exe",
		"msedgewebview2.exe", "crashpad_handler.exe", "smartscreen.exe", "msmpeng.exe",
		"securityhealthservice.exe", "securityhealthsystray.exe", "nissrv.exe",
		"googleupdate.exe", "microsoftedgeupdate.exe", "officeclicktorun.exe":
		return true
	}
	for _, part := range []string{
		"/windows/",
		"/programdata/microsoft/",
		"/microsoft/edgewebview/",
		"/windowsapps/microsoft.",
		"/windowsapps/microsoftwindows.",
	} {
		if strings.Contains(lowPath, part) {
			return true
		}
	}
	return false
}

func classify(goos, path string) (root, mode string) {
	clean := filepath.Clean(path)
	switch goos {
	case "windows":
		return classifyWindows(clean)
	case "darwin":
		return classifyDarwin(clean)
	default:
		return classifyLinux(clean)
	}
}

func classifyWindows(path string) (string, string) {
	if path == "" {
		return "", "name"
	}
	dir := filepath.Dir(path)
	low := strings.ToLower(filepath.ToSlash(dir))
	if windowsLoose(low, dir) {
		return dir, "name"
	}
	for {
		base := strings.ToLower(filepath.Base(dir))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		if base == "bin" || base == "resources" || base == "app" || winAppVer.MatchString(base) {
			dir = parent
			continue
		}
		break
	}
	if dir == "" || dir == "." {
		return filepath.Dir(path), "name"
	}
	return dir, "dir"
}

func windowsLoose(lowSlash, dir string) bool {
	if strings.HasSuffix(lowSlash, "/desktop") || strings.HasSuffix(lowSlash, "/downloads") {
		return true
	}
	vol := filepath.VolumeName(dir)
	rest := strings.TrimPrefix(dir, vol)
	rest = strings.Trim(rest, `/\`)
	return rest == ""
}

func classifyDarwin(path string) (string, string) {
	slash := filepath.ToSlash(path)
	low := strings.ToLower(slash)
	if i := strings.Index(low, ".app/contents/"); i >= 0 {
		return slash[:i+4], "dir"
	}
	dir := filepath.ToSlash(filepath.Dir(path))
	lowDir := strings.ToLower(dir)
	for _, bin := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if lowDir == bin {
			return dir, "name"
		}
	}
	if strings.HasSuffix(lowDir, "/.local/bin") {
		return dir, "name"
	}
	if path == "" {
		return "", "name"
	}
	return dir, "dir"
}

func classifyLinux(path string) (string, string) {
	slash := filepath.ToSlash(path)
	low := strings.ToLower(slash)
	dir := filepath.ToSlash(filepath.Dir(path))
	lowDir := strings.ToLower(dir)
	for _, bin := range []string{"/usr/bin", "/usr/local/bin", "/bin"} {
		if lowDir == bin {
			return dir, "name"
		}
	}
	if strings.HasSuffix(lowDir, "/.local/bin") {
		return dir, "name"
	}
	if strings.HasPrefix(low, "/opt/") {
		parts := strings.Split(strings.TrimPrefix(slash, "/"), "/")
		if len(parts) >= 2 {
			return "/" + parts[0] + "/" + parts[1], "dir"
		}
	}
	if path == "" {
		return "", "name"
	}
	return dir, "dir"
}

func displayName(exe string) string {
	base := exe
	ext := filepath.Ext(base)
	if ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" {
		return exe
	}
	return base
}

func stableID(exe, root, mode string) string {
	if mode == "dir" && root != "" {
		sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(root))))
		return "dir_" + hex.EncodeToString(sum[:12])
	}
	base := strings.ToLower(displayName(exe))
	id := strings.Trim(idRe.ReplaceAllString(base, "_"), "_")
	if id == "" {
		id = "app"
	}
	if len(id) > 48 {
		id = id[:48]
	}
	return id
}

func builtinID(goos, exe string) string {
	if goos == "" {
		goos = runtime.GOOS
	}
	want := strings.ToLower(exe)
	for _, id := range clashscript.AppIDs {
		for _, name := range clashscript.ProcessNames(goos, "amd64", id) {
			if strings.ToLower(name) == want {
				return id
			}
		}
	}
	return ""
}
