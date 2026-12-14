package appdiscover

import (
	"runtime"
	"strings"
	"testing"

	"proxy-box/internal/configstore"
)

func TestAggregateWindowsClustersAndDropsSystem(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows paths use the host separator")
	}
	apps := Aggregate("windows", []RawProcess{
		{Name: "[System Process]", Path: ""},
		{Name: "System", Path: ""},
		{Name: "Secure System", Path: ""},
		{Name: "Registry", Path: ""},
		{Name: "smss.exe", Path: ""},
		{Name: "wininit.exe", Path: ""},
		{Name: "services.exe", Path: ""},
		{Name: "winlogon.exe", Path: ""},
		{Name: "svchost.exe", Path: `C:\Windows\System32\svchost.exe`},
		{Name: "explorer.exe", Path: `C:\Windows\explorer.exe`},
		{Name: "RuntimeBroker.exe", Path: `C:\Windows\System32\RuntimeBroker.exe`},
		{Name: "msedgewebview2.exe", Path: `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\msedgewebview2.exe`},
		{Name: "ProxyBox.exe", Path: `C:\ProxyBox\ProxyBox.exe`},
		{Name: "mihomo.exe", Path: `C:\ProxyBox\core\mihomo.exe`},
		{Name: "Windsurf.exe", Path: `C:\Program Files\Windsurf\app-1.90.0\Windsurf.exe`},
		{Name: "Windsurf.exe", Path: `C:\Program Files\Windsurf\resources\app\Windsurf.exe`},
		{Name: "Discord.exe", Path: `C:\Users\me\Downloads\Discord.exe`},
		{Name: "Cursor.exe", Path: `C:\Users\me\AppData\Local\Programs\cursor\Cursor.exe`},
	})
	if len(apps) != 3 {
		t.Fatalf("apps %+v", apps)
	}
	if apps[0].Name != "Cursor" || apps[1].Name != "Discord" || apps[2].Name != "Windsurf" {
		t.Fatalf("expected alphabetical sort, got %+v", apps)
	}
	wind := findApp(apps, "Windsurf.exe")
	if wind.ProcessCount != 2 || wind.MatchMode != "dir" || !strings.EqualFold(wind.AppRoot, `C:\Program Files\Windsurf`) {
		t.Fatalf("windsurf %+v", wind)
	}
	discord := findApp(apps, "Discord.exe")
	if discord.MatchMode != "name" {
		t.Fatalf("discord %+v", discord)
	}
	cursor := findApp(apps, "Cursor.exe")
	if cursor.BuiltinID != "cursor" || cursor.MatchMode != "dir" {
		t.Fatalf("cursor %+v", cursor)
	}
}

func TestAggregateDarwinAndLinux(t *testing.T) {
	mac := Aggregate("darwin", []RawProcess{
		{Name: "kernel", Path: "/System/Library/Kernels/kernel"},
		{Name: "Cursor", Path: "/Applications/Cursor.app/Contents/MacOS/Cursor"},
		{Name: "Cursor Helper", Path: "/Applications/Cursor.app/Contents/Frameworks/Cursor Helper"},
		{Name: "rg", Path: "/opt/homebrew/bin/rg"},
		{Name: "mihomo", Path: "/usr/local/bin/mihomo"},
	})
	if len(mac) != 2 {
		t.Fatalf("mac %+v", mac)
	}
	cursor := findApp(mac, "Cursor")
	if cursor.MatchMode != "dir" || cursor.AppRoot != "/Applications/Cursor.app" || cursor.ProcessCount != 2 {
		t.Fatalf("cursor %+v", cursor)
	}
	rg := findApp(mac, "rg")
	if rg.MatchMode != "name" {
		t.Fatalf("rg %+v", rg)
	}
	linux := Aggregate("linux", []RawProcess{
		{Name: "systemd", Path: "/usr/lib/systemd/systemd"},
		{Name: "discord", Path: "/opt/discord/Discord"},
		{Name: "discord", Path: "/opt/discord/chrome-sandbox"},
		{Name: "curl", Path: "/usr/bin/curl"},
		{Name: "proxy-box", Path: "/usr/local/bin/proxy-box"},
	})
	if len(linux) != 2 {
		t.Fatalf("linux %+v", linux)
	}
	if app := findApp(linux, "Discord"); app.MatchMode != "dir" || app.AppRoot != "/opt/discord" || app.ProcessCount != 2 {
		t.Fatalf("discord %+v", app)
	}
	if app := findApp(linux, "curl"); app.MatchMode != "name" {
		t.Fatalf("curl %+v", app)
	}
}

func TestFromPathAndMergeSaved(t *testing.T) {
	app := DiscoveredApp{ID: "windsurf", Name: "Windsurf", ExeName: "Windsurf.exe", AppRoot: `D:\Apps\Windsurf`, MatchMode: "dir"}
	if runtime.GOOS == "windows" {
		got, err := FromPath("windows", `D:\Apps\Windsurf\Windsurf.exe`)
		if err != nil || got.Running || got.MatchMode != "dir" {
			t.Fatalf("from %+v %v", got, err)
		}
		app = got
	}
	merged := Merge([]DiscoveredApp{app}, []configstore.AppRouteRule{{
		ID: "saved_app", Name: "Saved", ExeName: "Saved.exe", MatchMode: "name", Policy: "direct", Enabled: true,
	}})
	if len(merged) != 2 || merged[1].Running || merged[1].ID != "saved_app" {
		t.Fatalf("merged %+v", merged)
	}
}

func findApp(apps []DiscoveredApp, exe string) DiscoveredApp {
	for _, app := range apps {
		if strings.EqualFold(app.ExeName, exe) {
			return app
		}
	}
	return DiscoveredApp{}
}

func TestDirectoryIDStableAndLegacyRuleStillMatches(t *testing.T) {
	main := RawProcess{Path: "/opt/suite/Main"}
	helper := RawProcess{Path: "/opt/suite/Helper"}
	a := Aggregate("linux", []RawProcess{main, helper})
	b := Aggregate("linux", []RawProcess{helper, main})
	if len(a) != 1 || len(b) != 1 || a[0].ID != b[0].ID {
		t.Fatalf("%+v vs %+v", a, b)
	}
	old := configstore.AppRouteRule{ID: "main_123456", MatchMode: "dir", AppRoot: a[0].AppRoot, Policy: "direct", Enabled: true}
	merged := Merge(b, []configstore.AppRouteRule{old})
	if len(merged) != 1 || merged[0].ID != old.ID || !merged[0].Running {
		t.Fatalf("merged %+v", merged)
	}
}
