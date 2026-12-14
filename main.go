package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/configurator"
	"proxy-box/internal/core"
	"proxy-box/internal/desktop"
	"proxy-box/internal/detector"
	"proxy-box/internal/diagnostics"
	"proxy-box/internal/launcher"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/platform"
	"proxy-box/internal/singleinstance"
	"proxy-box/internal/speedtest"
	"proxy-box/internal/sysproxy"
	"proxy-box/internal/tray"
	"proxy-box/internal/tunservice"
	"proxy-box/internal/updater"
)

//go:embed ui/*
var embeddedUI embed.FS

const appWindowTitle = "Proxy Box - 本地代理工作台"

type sseEvent struct {
	Type       string                    `json:"type"`
	Reason     string                    `json:"reason,omitempty"`
	ShouldDiag bool                      `json:"shouldDiag"`
	Snapshot   *detector.SystemSnapshot  `json:"snapshot,omitempty"`
	Update     *updater.DownloadProgress `json:"update,omitempty"`
	Core       *coreEvent                `json:"core,omitempty"`
	Speedtest  *speedtest.Progress       `json:"speedtest,omitempty"`
}

type sseHub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

func newSSEHub() *sseHub {
	return &sseHub{clients: make(map[chan []byte]struct{})}
}

const sseClientBuffer = 32

func (h *sseHub) subscribe() chan []byte {
	ch := make(chan []byte, sseClientBuffer)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *sseHub) unsubscribe(ch chan []byte) {
	h.mu.Lock()
	delete(h.clients, ch)
	h.mu.Unlock()
	close(ch)
}

func (h *sseHub) broadcast(ev sseEvent) {
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		enqueueSSE(ch, data)
	}
}

// enqueueSSE keeps the newest frame. A full buffer drops the oldest frame.
func enqueueSSE(ch chan []byte, data []byte) {
	select {
	case ch <- data:
		return
	default:
	}
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- data:
	default:
	}
}

func main() {
	launchTarget := flag.String("launch", "", "Launch cursor, antigravity, or codex through the builtin proxy")
	selfTest := flag.Bool("self-test", false, "Run non-destructive self-test JSON output and exit")
	optimizeNow := flag.Bool("optimize", false, "Run optimal compliant node selection and print JSON result")
	showVersion := flag.Bool("version", false, "Print Proxy Box version and exit")
	restarted := flag.Bool("restarted", false, "Internal flag indicating process was restarted after self-update")
	webMode := flag.Bool("web", false, "Open the UI in the system browser instead of a native window")
	tunService := flag.Bool("tun-service", false, "Run the privileged TUN helper")
	serviceInstall := flag.Bool("service-install", false, "Install the TUN helper")
	serviceUninstall := flag.Bool("service-uninstall", false, "Remove the TUN helper")
	serviceCore := flag.String("service-core", "", "Core directory for the TUN helper")
	flag.Parse()

	if *tunService || *serviceInstall || *serviceUninstall {
		os.Exit(runTunCommand(*tunService, *serviceInstall, *serviceUninstall, *serviceCore))
	}

	if takeEarlyCLI(os.Stdout, *showVersion, *selfTest, updater.CleanupOldBinary, runSelfTest) {
		return
	}

	if *optimizeNow {
		snap := detector.DetectAll()
		res, err := detector.OptimizeClientNode(snap.ActiveClient)
		if err != nil {
			fmt.Println("ERR:", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))
		return
	}

	if *launchTarget != "" {
		runQuickLaunch(*launchTarget)
		return
	}

	native := !*webMode && desktop.Native()
	if native {
		runtime.LockOSThread()
	}

	lock, err := singleinstance.Acquire(singleinstance.Options{
		Title:     appWindowTitle,
		Restarted: *restarted,
	})
	if errors.Is(err, singleinstance.ErrAlreadyRunning) {
		return
	}
	if err != nil {
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	defer lock.Release()
	_ = sysproxy.RecoverIfStale(false)
	if settings, err := configstore.LoadCoreSettings(); err == nil && !settings.Enabled {
		_, _ = configurator.RestoreAll()
	}

	appUpdater := updater.New(appVersion)
	hub := newSSEHub()
	rt, err := newAppRuntime(hub)
	if err != nil {
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	sched := startSubScheduler(rt)
	watchCtx, stopWatch := context.WithCancel(context.Background())
	stopRuntime := func() {
		stopWatch()
		sched.Stop()
		rt.Shutdown()
	}
	defer stopRuntime()

	if !native {
		desktop.UseManualPaths()
		srvURL, err := startLocalAPIServer(hub, rt, appUpdater, func() {
			stopRuntime()
			lock.Release()
		}, func() {
			requestUITerminate(nil, lock.Release, os.Exit, 3*time.Second)
		})
		if err != nil {
			showMessageBox("Proxy Box 启动失败", "无法启动本地控制服务: "+err.Error(), 0x10)
			return
		}
		go rt.bootCore()
		go startLiveWatcher(watchCtx, hub, nil, rt)
		if err := desktop.OpenBrowser(srvURL, stopRuntime); err != nil {
			showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		}
		return
	}

	dataDir, err := platform.WebViewDataDir()
	if err != nil {
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	hide := func() bool {
		cfg, _ := configstore.LoadConfig()
		return cfg.MinimizeToTray
	}
	app, err := desktop.New(desktop.WindowOptions{
		Title:       appWindowTitle,
		Width:       1180,
		Height:      780,
		DataDir:     dataDir,
		OnCloseHide: hide,
	})
	if err != nil {
		if errors.Is(err, desktop.ErrWebViewRuntime) {
			showMessageBox("缺少 WebView2 运行时", "未检测到 Microsoft Edge WebView2 Runtime，请安装后再运行。", 0x10)
			return
		}
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	defer closeDesktop(app)
	lock.SetActivate(func() { present(app) })

	var quitApp *quitSeq
	var trayMgr *tray.Manager
	trayMgr = tray.NewManager(func(menuID int, arg string) {
		if trayMenuCommand(menuID) {
			rt.handleTrayCommand(menuID, arg, trayMgr.NotifyBalloon)
			return
		}
		switch menuID {
		case tray.MenuShowWindow:
			present(app)
		case tray.MenuLaunchAntigrav:
			snap := detector.DetectAll()
			if err := quickSyncAndLaunch("antigravity", false); err != nil {
				trayMgr.NotifyBalloon("启动 Antigravity 失败", err.Error())
			} else {
				trayMgr.NotifyBalloon("已代理启动 Antigravity", fmt.Sprintf("已对接 %s (%s)", snap.ActiveClient.Name, snap.ActiveClient.ProxyURL))
			}
		case tray.MenuLaunchCursor:
			snap := detector.DetectAll()
			if err := quickSyncAndLaunch("cursor", false); err != nil {
				trayMgr.NotifyBalloon("启动 Cursor 失败", err.Error())
			} else {
				trayMgr.NotifyBalloon("已代理启动 Cursor", fmt.Sprintf("已禁用 HTTP/2 并对接 %s (%s)", snap.ActiveClient.Name, snap.ActiveClient.ProxyURL))
			}
		case tray.MenuApplyAll:
			rt.applyEnabledFromTray(trayMgr.NotifyBalloon)
		case tray.MenuRestoreAll:
			msg, err := rt.restoreAllManaged(context.Background())
			if err != nil {
				trayMgr.NotifyBalloon("还原失败", err.Error())
			} else {
				trayMgr.NotifyBalloon("已还原默认配置", msg)
			}
		case tray.MenuCheckUpdate:
			present(app)
			hub.broadcast(sseEvent{Type: "open_update"})
		case tray.MenuQuit:
			quitApp.run()
		}
	}, hide)

	trayMgr.SetMenu(func() []tray.MenuItem {
		return buildTrayMenu(rt.cachedTrayState())
	})
	trayMgr.SetShutdown(stopRuntime)
	quitApp = &quitSeq{
		shutdown: stopRuntime,
		cleanup:  trayMgr.Cleanup,
		release:  lock.Release,
		win: func() uiQuitter {
			return app
		},
		exit:    os.Exit,
		timeout: 3 * time.Second,
	}

	srvURL, err := startLocalAPIServer(hub, rt, appUpdater, func() {
		stopRuntime()
		lock.Release()
		trayMgr.Cleanup()
	}, func() {
		requestUITerminate(app, lock.Release, os.Exit, 3*time.Second)
	})
	if err != nil {
		showMessageBox("Proxy Box 启动失败", "无法启动本地控制服务: "+err.Error(), 0x10)
		return
	}
	go rt.bootCore()
	trayMgr.Start(appWindowTitle)
	defer trayMgr.Cleanup()

	go startLiveWatcher(watchCtx, hub, trayMgr, rt)

	app.Dispatch(func() {
		if h, ok := app.(interface{ Handle() uintptr }); ok {
			trayMgr.AttachMainWindow(h.Handle())
		}
	})
	app.Navigate(srvURL)
	_ = app.Run()
}

func startLiveWatcher(ctx context.Context, hub *sseHub, trayMgr *tray.Manager, rt *appRuntime) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	prevStamp := detector.FastConfigStamp()
	prevSnap := detector.DetectAll()
	go rt.watchSelection(ctx, core.ProxyGroupName)
	go rt.watchSelection(ctx, mihomo.AIGroupName)

	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()
	tickCount := 0

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if ctx.Err() != nil {
			return
		}
		tickCount++
		currStamp := detector.FastConfigStamp()
		stampChanged := currStamp != prevStamp

		// Run full DetectAll immediately on any config/subscription file change, or every ~3.6s for live node/process changes
		if !stampChanged && tickCount%3 != 0 {
			continue
		}

		curr := detector.DetectAll()
		cfg := curr.AppConfig
		if ctx.Err() != nil {
			return
		}
		prevClient := prevSnap.ActiveClient
		currClient := curr.ActiveClient

		clientOrPortChanged := currClient.ID != prevClient.ID || currClient.ProxyURL != prevClient.ProxyURL || currClient.DedicatedPortActive != prevClient.DedicatedPortActive
		profileChanged := currClient.ActiveProfileUID != prevClient.ActiveProfileUID ||
			currClient.ActiveProfileName != prevClient.ActiveProfileName ||
			(currClient.ConfigModUnix != 0 && currClient.ConfigModUnix != prevClient.ConfigModUnix)
		tunChanged := currClient.TunEnabled != prevClient.TunEnabled
		nodeChanged := currClient.ActiveNode != prevClient.ActiveNode
		extNodeChanged := currClient.ExternalNode != prevClient.ExternalNode
		reachChanged := currClient.PortReachable != prevClient.PortReachable

		var reasons []string
		shouldDiag := false

		// 1. Auto-sync IDE proxy ports when active client, mixed port, or dedicated isolated port changes
		if clientOrPortChanged && currClient.PortReachable && cfg.IsAutoSyncEnabled() {
			subs, subErr := configstore.LoadSubscriptions()
			_, reason, err := rt.syncLiveApps(cfg, currClient, subs, subErr)
			if err != nil {
				reasons = append(reasons, err.Error())
			} else if reason != "" {
				reasons = append(reasons, reason)
			}
			shouldDiag = true
		}

		if profileChanged {
			reasons = append(reasons, fmt.Sprintf("检测到订阅/配置更新（%s）", currClient.ActiveProfileName))
			shouldDiag = true
		}

		if tunChanged && len(reasons) == 0 {
			if curr.ActiveClient.TunEnabled {
				reasons = append(reasons, fmt.Sprintf("%s 已切换为 TUN 模式", curr.ActiveClient.Name))
			} else {
				reasons = append(reasons, fmt.Sprintf("%s 已切换为免 TUN 模式", curr.ActiveClient.Name))
			}
		}

		if nodeChanged || reachChanged {
			shouldDiag = true
		}

		anythingChanged := stampChanged || clientOrPortChanged || profileChanged || tunChanged || nodeChanged || extNodeChanged || reachChanged
		if anythingChanged {
			prevStamp = detector.FastConfigStamp()
			prevSnap = curr

			reasonText := strings.Join(reasons, "；")
			hub.broadcast(sseEvent{
				Type:       "sync",
				Reason:     reasonText,
				ShouldDiag: shouldDiag,
				Snapshot:   &curr,
			})
		}
	}
}

func startLocalAPIServer(hub *sseHub, rt *appRuntime, appUpdater *updater.Updater, onBeforeRestart func(), onAfterRestart func()) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}

	uiSub, err := fs.Sub(embeddedUI, "ui")
	if err != nil {
		return "", err
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(uiSub)))
	if rt != nil {
		rt.register(mux)
		mux.HandleFunc("/api/tools/toggle", rt.handleToolsToggle)
		mux.HandleFunc("/api/one-click", rt.handleOneClick)
		mux.HandleFunc("/api/restore-all", rt.handleRestoreAll)
		mux.HandleFunc("/api/diagnostics", rt.handleDiagnostics)
	}

	mux.HandleFunc("/api/events", handleEvents(hub))
	mux.HandleFunc("/api/snapshot", handleSnapshot)
	if rt != nil {
		mux.HandleFunc("/api/optimize-node", rt.handleOptimizeNode)
	}
	mux.HandleFunc("/api/launch", handleLaunch)
	mux.HandleFunc("/api/shortcut", handleShortcut)
	mux.HandleFunc("/api/open-backups", handleOpenBackups)
	mux.HandleFunc("/api/open-path", handleOpenPath)
	mux.HandleFunc("/api/browse-exe", handleBrowseExe)
	mux.HandleFunc("/api/save-config", handleSaveConfig)
	mux.HandleFunc("/api/version", handleVersion(appUpdater))
	mux.HandleFunc("/api/open-url", handleOpenURL)

	registerUpdateRoutes(mux, hub, appUpdater, onBeforeRestart, onAfterRestart)

	token, err := newSessionToken()
	if err != nil {
		_ = ln.Close()
		return "", err
	}
	guard := newAPIGuard(token, ln.Addr().String())
	go func() {
		_ = http.Serve(ln, guard.wrap(mux))
	}()

	return guard.bootstrapURL(), nil
}

func takeEarlyCLI(w io.Writer, showVersion, selfTest bool, cleanup func(), selfTestFn func()) bool {
	if showVersion {
		fmt.Fprintln(w, versionLine())
		return true
	}
	if cleanup != nil {
		cleanup()
	}
	if selfTest {
		if selfTestFn != nil {
			selfTestFn()
		}
		return true
	}
	return false
}

var detectSnapshot = detector.DetectAll

var launchWithProxy = launcher.LaunchTargetWithProxy

func quickSyncAndLaunch(targetID string, restartIfRunning bool) error {
	snap := detectSnapshot()
	var exePath string
	for _, t := range snap.Targets {
		if t.ID == targetID {
			exePath = t.ExePath
			break
		}
	}
	port := snap.ActiveClient.DedicatedPort
	if port <= 0 {
		port = 27892
	}
	proxyURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if snap.AppConfig.IsAppEnabled(targetID) {
		_, _ = configurator.ApplyTarget(targetID, proxyURL)
	}
	return launchWithProxy(targetID, exePath, proxyURL, restartIfRunning)
}

func runQuickLaunch(targetID string) {
	snap := detector.DetectAll()
	if !snap.ActiveClient.PortReachable {
		showMessageBox(
			"内置内核端口未就绪",
			fmt.Sprintf("未能连接到内置内核端口 (%s)，请先启动 Proxy Box 内核后重试。", snap.ActiveClient.ProxyURL),
			0x30,
		)
		return
	}
	if err := quickSyncAndLaunch(strings.ToLower(strings.TrimSpace(targetID)), false); err != nil {
		showMessageBox("启动失败", err.Error(), 0x10)
	}
}

func runSelfTest() {
	snap := detector.DetectAll()
	rep := diagnostics.RunDiagnostics(snap.ActiveClient.Name, snap.ActiveClient.ProxyHost, snap.ActiveClient.MixedPort)
	out, _ := json.MarshalIndent(map[string]any{
		"snapshot":    snap,
		"diagnostics": rep,
	}, "", "  ")
	fmt.Println(string(out))
}

var openAppOrPathFn = launcher.OpenAppOrPath
var openURLFn = launcher.OpenURL

func handleOpenBackups(rw http.ResponseWriter, r *http.Request) {
	dir, err := configstore.BaseDir()
	if err != nil {
		writeErr(rw, err)
		return
	}
	if err := openAppOrPathFn(dir); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func handleOpenPath(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		Path   string `json:"path"`
		Parent bool   `json:"parent"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	target := strings.TrimSpace(req.Path)
	if target == "" {
		writeUserErr(rw, fmt.Errorf("路径为空"))
		return
	}
	target = filepath.Clean(target)
	if req.Parent {
		target = filepath.Dir(target)
	}
	if err := os.MkdirAll(target, 0755); err != nil {
		writeUserErr(rw, err)
		return
	}
	if err := openAppOrPathFn(target); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func runTunCommand(resident, install, uninstall bool, coreDir string) int {
	if resident {
		if err := tunservice.RunResident(coreDir); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			return 1
		}
		return 0
	}
	var err error
	if uninstall {
		err = tunservice.Uninstall(coreDir)
	} else if install {
		err = tunservice.Install(coreDir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		if strings.TrimSpace(coreDir) != "" {
			_ = tunservice.WriteTokenFile(filepath.Join(coreDir, tunservice.ServiceErrFile), []byte(err.Error()))
		}
		return 1
	}
	if strings.TrimSpace(coreDir) != "" {
		_ = os.Remove(filepath.Join(coreDir, tunservice.ServiceErrFile))
	}
	return 0
}

func handleOpenURL(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(rw, err)
		return
	}
	if err := openURLFn(req.URL); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func writeJSON(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(v)
}

func writeErr(rw http.ResponseWriter, err error) {
	writeJSON(rw, http.StatusBadRequest, map[string]any{"error": err.Error()})
}

func showMessageBox(title, text string, style uintptr) {
	desktop.Alert(title, text, style&0xF0 == 0x10)
}

func openFileDialogExe() string {
	title, filter := fileDialogChoice(runtime.GOOS, "app")
	return browseFile(title, filter)
}

func openFileDialogCore() string {
	title, filter := fileDialogChoice(runtime.GOOS, "core")
	return browseFile(title, filter)
}

func fileDialogChoice(goos, kind string) (string, desktop.FileFilter) {
	if goos == "windows" {
		if kind == "core" {
			return "选择 mihomo.exe 或 zip 压缩包", desktop.FileFilter{
				Name:    "内核文件 (*.exe;*.zip)",
				Pattern: "*.exe;*.zip",
			}
		}
		return "选择应用程序可执行文件 (.exe)", desktop.FileFilter{
			Name:    "可执行程序 (*.exe)",
			Pattern: "*.exe",
		}
	}
	if kind == "core" {
		return "选择 mihomo、.gz 或 .zip", desktop.FileFilter{Name: "所有文件", Pattern: "*"}
	}
	return "选择应用程序", desktop.FileFilter{Name: "所有文件", Pattern: "*"}
}

func browseFile(title string, filter desktop.FileFilter) string {
	path, err := desktop.Browse(title, []desktop.FileFilter{filter})
	if err != nil {
		if errors.Is(err, desktop.ErrManualPath) {
			showMessageBox("选择文件", "当前为浏览器模式，请手动粘贴路径。", 0x30)
		}
		return ""
	}
	return path
}

func present(app desktop.App) {
	if app == nil {
		return
	}
	app.Dispatch(func() { app.Show() })
}

func closeDesktop(app desktop.App) {
	c, ok := app.(interface{ Close() })
	if ok {
		c.Close()
	}
}
