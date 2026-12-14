package core

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

type nodePin struct{ node, provider string }

func (p nodePin) group() string {
	sum := sha256.Sum256([]byte(p.provider + "\x00" + p.node))
	return fmt.Sprintf("PB-PIN-%x", sum[:10])
}

func policyTarget(policy, node, provider string) string {
	switch policy {
	case "direct":
		return DirectName
	case "proxy":
		return ProxyGroupName
	case "dedicated":
		return mihomo.AIGroupName
	case "node":
		if clashscript.ValidNode(node) && providerIDRe.MatchString(provider) {
			return (nodePin{node, provider}).group()
		}
	}
	return ""
}

func customRouting(params ConfigParams) ([]string, []nodePin, error) {
	var rules []string
	var pins []nodePin
	seen := map[nodePin]bool{}
	add := func(rule, node, provider string) {
		rules = append(rules, rule)
		pin := nodePin{node, provider}
		if node != "" && !seen[pin] {
			seen[pin] = true
			pins = append(pins, pin)
		}
	}
	for _, app := range params.AppRoutes {
		if !app.Enabled {
			continue
		}
		if rule, ok := appRouteRule(app); ok {
			add(rule, app.Node, app.Provider)
		} else if app.Policy == "node" {
			return nil, nil, fmt.Errorf("无效的应用节点绑定")
		}
	}
	sites := make([]clashscript.SiteRoute, 0, len(params.SiteRoutes))
	for _, site := range params.SiteRoutes {
		if !site.Enabled {
			continue
		}
		if err := site.Normalize(); err != nil {
			return nil, nil, err
		}
		sites = append(sites, site)
	}
	// Most specific domain first; exact beats suffix at the same domain.
	sort.SliceStable(sites, func(i, j int) bool {
		a, b := sites[i], sites[j]
		if len(a.Domain) != len(b.Domain) {
			return len(a.Domain) > len(b.Domain)
		}
		return a.MatchMode < b.MatchMode
	})
	for _, site := range sites {
		target := policyTarget(site.Policy, site.Node, site.Provider)
		if target == "" {
			return nil, nil, fmt.Errorf("无效的网站节点绑定")
		}
		kind := "DOMAIN"
		if site.MatchMode == "suffix" {
			kind = "DOMAIN-SUFFIX"
		}
		add(kind+","+site.Domain+","+target, site.Node, site.Provider)
	}
	return rules, pins, nil
}

// Provider nodes cannot be referenced as static proxies. A singleton
// selector remains pinned even when the main selector changes.
func (p nodePin) write(b *strings.Builder, providers []ProviderSpec) {
	for _, s := range providers {
		if s.ID != p.provider {
			continue
		}
		name := p.node
		if len(providers) > 1 {
			prefix := s.Name
			if prefix == "" {
				prefix = s.ID
			}
			name = "[" + prefix + "] " + name
		}
		// mihomo uses a backtick to split multiple filter expressions.
		pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(name), "\x60", "\\x60") + "$"
		writeGroup(b, p.group(), "select", nil, []string{s.ID}, "", "")
		fmt.Fprintf(b, "    filter: %s\n    empty-fallback: REJECT\n    hidden: true\n", yamlSingle(pattern))
		return
	}
	writeGroup(b, p.group(), "select", []string{"REJECT"}, nil, "", "")
	b.WriteString("    hidden: true\n")
}
