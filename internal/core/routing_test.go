package core

import (
	"regexp"
	"strings"
	"testing"

	"proxy-box/internal/clashscript"

	"gopkg.in/yaml.v3"
)

func TestPinnedSitesAndProcesses(t *testing.T) {
	node := "US [01] + | Test, O'Brien"
	p := ConfigParams{Mode: ModeRule, AppRoutes: []AppRoute{{Enabled: true, MatchMode: "name", ExeName: "editor", Policy: "node", Node: node, Provider: "first"}},
		SiteRoutes: []clashscript.SiteRoute{
			{Enabled: true, Domain: "openai.com", MatchMode: "suffix", Policy: "direct"},
			{Enabled: true, Domain: "api.openai.com", MatchMode: "suffix", Policy: "proxy"},
			{Enabled: true, Domain: "api.openai.com", MatchMode: "exact", Policy: "node", Node: node, Provider: "first"},
			{Enabled: false, Domain: "ignored.example", MatchMode: "exact", Policy: "direct"},
		}}
	providers := []ProviderSpec{{ID: "first", Name: "Office", Enabled: true}, {ID: "second", Enabled: true}}
	group := (nodePin{node, "first"}).group()
	raw, err := Render(p, providers)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Groups []struct {
			Name, Filter string
			Use          []string
			Empty        string `yaml:"empty-fallback"`
		} `yaml:"proxy-groups"`
		Rules []string
		Sub   map[string][]string `yaml:"sub-rules"`
	}
	if err := yaml.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Groups) != 6 {
		t.Fatalf("dedup failed: %d", len(out.Groups))
	}
	pin := out.Groups[5]
	if pin.Name != group || pin.Empty != "REJECT" || len(pin.Use) != 1 || pin.Use[0] != "first" {
		t.Fatalf("pin %+v", pin)
	}
	pattern := regexp.MustCompile(pin.Filter)
	if !pattern.MatchString("[Office] "+node) || pattern.MatchString("[Office] "+node+"1") {
		t.Fatal(pin.Filter)
	}
	expected := []string{"PROCESS-NAME,editor," + group, "DOMAIN,api.openai.com," + group, "DOMAIN-SUFFIX,api.openai.com,PROXY", "DOMAIN-SUFFIX,openai.com,DIRECT"}
	for i, s := range expected {
		if out.Rules[i+6] != s || out.Sub["pb-dedicated"][i] != s {
			t.Fatal(out.Rules, out.Sub)
		}
	}
	if strings.Contains(raw, "ignored.example") || !strings.Contains(raw, "rule: pb-dedicated") || out.Sub["pb-dedicated"][4] != "MATCH,"+clashscript.AIGroupName {
		t.Fatal(out.Sub)
	}
	raw, err = Render(p, providers[1:])
	if err != nil || !strings.Contains(raw, "name: '"+group+"'\n    type: select\n    proxies:\n      - 'REJECT'") {
		t.Fatal(err, raw)
	}
	p.Mode = ModeGlobal
	raw, err = Render(p, providers[:1])
	if err != nil || strings.Contains(raw, "sub-rules:") || strings.Contains(raw, "Office") {
		t.Fatal(err, raw)
	}
}
