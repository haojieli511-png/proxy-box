package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
)

type routeTarget struct {
	Node         string `json:"node"`
	Provider     string `json:"provider"`
	Subscription string `json:"subscription"`
}

func (a *appRuntime) controller() (*mihomo.Client, error) {
	if a.core == nil {
		return nil, core.ErrNotRunning
	}
	st := a.core.Status()
	if !st.Running || st.Ports.Controller <= 0 {
		return nil, core.ErrNotRunning
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return nil, err
	}
	return mihomo.NewClient(fmt.Sprintf("127.0.0.1:%d", st.Ports.Controller), settings.Secret), nil
}

func (a *appRuntime) routeTargets(ctx context.Context) ([]routeTarget, error) {
	mc, err := a.controller()
	if err != nil {
		return nil, err
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return nil, err
	}
	specs := providerSpecs(subs)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	nodes, err := mc.ProviderNodes(ctx)
	if err != nil {
		return nil, err
	}
	targets := []routeTarget{}
	for _, spec := range specs {
		title := spec.Name
		if title == "" {
			title = spec.ID
		}
		for _, name := range nodes[spec.ID] {
			if len(specs) > 1 {
				var ok bool
				name, ok = strings.CutPrefix(name, "["+title+"] ")
				if !ok {
					continue
				}
			}
			if !clashscript.ValidNode(name) {
				continue
			}
			targets = append(targets, routeTarget{Node: name, Provider: spec.ID, Subscription: title})
		}
	}
	sort.SliceStable(targets, func(i, j int) bool { return targets[i].Node < targets[j].Node })
	return targets, nil
}

func (a *appRuntime) checkPin(ctx context.Context, node, provider string) error {
	if !clashscript.ValidNode(node) || !subIDRe.MatchString(provider) {
		return errors.New("请选择有效节点")
	}
	targets, err := a.routeTargets(ctx)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if target.Node == node && target.Provider == provider {
			return nil
		}
	}
	return errors.New("未找到此订阅中的节点，请刷新后重试")
}

func (a *appRuntime) handleRouteTargets(w http.ResponseWriter, r *http.Request) {
	targets, err := a.routeTargets(r.Context())
	if err != nil {
		writeUserErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": targets})
}

// Only restore the routing fields, leaving unrelated preferences untouched.
func (a *appRuntime) changeRoutes(ctx context.Context, edit func(*configstore.AppConfig) error) (configstore.AppConfig, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	var old configstore.AppConfig
	err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
		old = *cfg
		return edit(cfg)
	})
	if err != nil {
		return old, err
	}
	if a.core != nil && a.core.Status().Running {
		if err := a.reloadLive(ctx, nil); err != nil {
			rollbackErr := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
				cfg.AppRoutes = old.AppRoutes
				cfg.SiteRoutes = old.SiteRoutes
				return nil
			})
			return old, errors.Join(err, rollbackErr)
		}
	}
	return configstore.LoadConfig()
}

func (a *appRuntime) handleSites(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		cfg, err := configstore.LoadConfig()
		if err != nil {
			writeUserErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"sites": cfg.SiteRoutes})
		return
	}
	var req clashscript.SiteRoute
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeUserErr(w, err)
		return
	}
	remove := r.Method == http.MethodDelete
	if remove {
		req.Policy = "direct"
	}
	if err := req.Normalize(); err != nil {
		writeUserErr(w, err)
		return
	}
	if req.Policy == "node" && req.Enabled {
		if err := a.checkPin(r.Context(), req.Node, req.Provider); err != nil {
			writeUserErr(w, err)
			return
		}
	}
	cfg, err := a.changeRoutes(r.Context(), func(cfg *configstore.AppConfig) error {
		next := make([]clashscript.SiteRoute, 0, len(cfg.SiteRoutes)+1)
		for _, site := range cfg.SiteRoutes {
			if site.Domain != req.Domain || site.MatchMode != req.MatchMode {
				next = append(next, site)
			}
		}
		if !remove {
			next = append(next, req)
		}
		cfg.SiteRoutes = next
		return nil
	})
	if err != nil {
		writeUserErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "sites": cfg.SiteRoutes})
}
