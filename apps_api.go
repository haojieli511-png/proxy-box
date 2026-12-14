package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"sort"
	"strings"

	"proxy-box/internal/appdiscover"
	"proxy-box/internal/configstore"
)

type appRouteView struct {
	appdiscover.DiscoveredApp
	Node     string `json:"node,omitempty"`
	Provider string `json:"provider,omitempty"`
	Policy   string `json:"policy"`
	Enabled  bool   `json:"enabled"`
}

func (a *appRuntime) registerApps(mux *http.ServeMux) {
	mux.HandleFunc("/api/routes/sites", a.handleSites)
	mux.HandleFunc("/api/routes/targets", a.handleRouteTargets)
	mux.HandleFunc("/api/connections", a.handleConnections)
	mux.HandleFunc("/api/apps/discover", a.handleAppsDiscover)
	mux.HandleFunc("/api/apps/routes", a.handleAppRoutes)
	mux.HandleFunc("/api/apps/browse", a.handleAppsBrowse)
}

func (a *appRuntime) handleAppsDiscover(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeUserErr(rw, errors.New("请使用 GET"))
		return
	}
	procs, err := appdiscover.Scan()
	if err != nil {
		procs = nil
	}
	cfg, err := configstore.LoadConfig()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	found := appdiscover.Merge(appdiscover.Aggregate(runtime.GOOS, procs), cfg.AppRoutes)
	saved := map[string]configstore.AppRouteRule{}
	for _, rule := range cfg.AppRoutes {
		saved[rule.ID] = rule
	}
	views := make([]appRouteView, 0, len(found))
	for _, app := range found {
		view := appRouteView{DiscoveredApp: app, Policy: "default"}
		if rule, ok := saved[app.ID]; ok {
			view.Policy = rule.Policy
			view.Node, view.Provider = rule.Node, rule.Provider
			view.Enabled = rule.Enabled
		}
		views = append(views, view)
	}
	sort.SliceStable(views, func(i, j int) bool {
		ci := views[i].Enabled && views[i].Policy != "" && views[i].Policy != "default"
		cj := views[j].Enabled && views[j].Policy != "" && views[j].Policy != "default"
		if ci != cj {
			return ci
		}
		if views[i].Running != views[j].Running {
			return views[i].Running
		}
		return strings.ToLower(views[i].Name) < strings.ToLower(views[j].Name)
	})
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true, "apps": views})
}

func (a *appRuntime) handleAppRoutes(rw http.ResponseWriter, r *http.Request) {
	var req configstore.AppRouteRule
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && r.ContentLength != 0 {
			writeUserErr(rw, err)
			return
		}
	}
	req.ID = strings.ToLower(strings.TrimSpace(req.ID))
	req.Policy = strings.ToLower(strings.TrimSpace(req.Policy))
	req.MatchMode = strings.ToLower(strings.TrimSpace(req.MatchMode))
	if req.ID == "" {
		app, err := appdiscover.FromPath(runtime.GOOS, firstNonEmpty(req.ExeName, req.AppRoot))
		if err != nil {
			writeUserErr(rw, errors.New("缺少应用标识"))
			return
		}
		req.ID = app.ID
		req.ExeName = app.ExeName
		if req.AppRoot == "" {
			req.AppRoot = app.AppRoot
		}
		if req.MatchMode == "" {
			req.MatchMode = app.MatchMode
		}
		if req.Name == "" {
			req.Name = app.Name
		}
	}
	remove := r.Method == http.MethodDelete || strings.EqualFold(req.Policy, "default")
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodDelete {
		writeUserErr(rw, errors.New("请使用 POST、PUT 或 DELETE"))
		return
	}
	if !remove && req.Policy == "node" {
		if err := a.checkPin(r.Context(), req.Node, req.Provider); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	if !remove && (strings.ContainsAny(req.AppRoot, ",\r\n") || strings.ContainsAny(req.ExeName, ",\r\n")) {
		writeUserErr(rw, errors.New("应用路径不能包含逗号或换行"))
		return
	}
	cfg, err := a.changeRoutes(r.Context(), func(cfg *configstore.AppConfig) error {
		next := make([]configstore.AppRouteRule, 0, len(cfg.AppRoutes))
		replaced := false
		for _, cur := range cfg.AppRoutes {
			sameDir := req.MatchMode == "dir" && cur.MatchMode == "dir" &&
				req.AppRoot != "" && strings.EqualFold(cur.AppRoot, req.AppRoot)
			if cur.ID == req.ID || sameDir {
				if remove {
					replaced = true
					continue
				}
				cur.Name = firstNonEmpty(req.Name, cur.Name)
				cur.ExeName = firstNonEmpty(req.ExeName, cur.ExeName)
				cur.AppRoot = firstNonEmpty(req.AppRoot, cur.AppRoot)
				if req.MatchMode != "" {
					cur.MatchMode = req.MatchMode
				}
				if req.Policy != "" {
					cur.Policy = req.Policy
					cur.Node, cur.Provider = req.Node, req.Provider
				}
				cur.Enabled = req.Enabled
				next = append(next, cur)
				replaced = true
				continue
			}
			next = append(next, cur)
		}
		if !replaced && !remove {
			if strings.TrimSpace(req.ExeName) == "" && strings.TrimSpace(req.AppRoot) == "" {
				return errors.New("应用路径不完整")
			}
			if req.Policy == "" {
				req.Policy = "dedicated"
			}
			if req.MatchMode == "" {
				req.MatchMode = "dir"
			}
			req.Enabled = true
			next = append(next, req)
		}
		if len(configstore.NormalizeAppRoutes(next)) != len(next) {
			return errors.New("应用分流规则无效")
		}
		cfg.AppRoutes = next
		return nil
	})
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true, "appRoutes": cfg.AppRoutes})
}

func (a *appRuntime) handleAppsBrowse(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	path := strings.TrimSpace(openFileDialogExe())
	if path == "" {
		writeJSON(rw, http.StatusOK, map[string]any{"ok": false, "manual": true, "message": "当前模式请手动输入应用路径"})
		return
	}
	app, err := appdiscover.FromPath(runtime.GOOS, path)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true, "app": app})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
