package clashscript

import (
	"errors"
	"net/netip"
	"regexp"
	"strings"
)

// SiteRoute uses the original node name inside the subscription, without
// the display prefix added when more than one provider is enabled.
type SiteRoute struct {
	Domain    string `json:"domain"`
	MatchMode string `json:"matchMode"`
	Policy    string `json:"policy"`
	Node      string `json:"node,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Enabled   bool   `json:"enabled"`
}

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func Domain(raw string) (string, error) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	invalid := errors.New("请输入完整域名，如 example.com，不含协议、路径或通配符")
	if len(d) > 253 || !strings.Contains(d, ".") {
		return "", invalid
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return "", invalid
	}
	for _, s := range strings.Split(d, ".") {
		if !label.MatchString(s) {
			return "", invalid
		}
	}
	return d, nil
}

func (r *SiteRoute) Normalize() error {
	d, err := Domain(r.Domain)
	if err != nil {
		return err
	}
	r.Domain = d
	if r.MatchMode != "exact" && r.MatchMode != "suffix" {
		return errors.New("请选择完整域名或包含子域名")
	}
	switch r.Policy {
	case "dedicated", "proxy", "direct":
		r.Node = ""
		r.Provider = ""
	case "node":
		if !ValidNode(r.Node) {
			return errors.New("请选择有效节点")
		}
	default:
		return errors.New("网站分流策略无效")
	}
	return nil
}

func ValidNode(name string) bool {
	return strings.TrimSpace(name) != "" && len(name) <= 512 && !strings.ContainsAny(name, "\x00\r\n")
}
