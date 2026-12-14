package configstore

import "fmt"

// SelectionPolicy is per channel. Zero is valid for both switch thresholds.
// Populate defaults before decoding JSON so an omitted value differs from 0.
type SelectionPolicy struct {
	DelayMinutes    int  `json:"delayMinutes"`
	OptimizeMinutes int  `json:"optimizeMinutes"`
	RetrySeconds    int  `json:"retrySeconds"`
	CooldownMinutes int  `json:"cooldownMinutes"`
	MinGain         int  `json:"minGain"`
	RespectManual   bool `json:"respectManual"`
}

func DefaultSelectionPolicy() SelectionPolicy {
	return SelectionPolicy{DelayMinutes: 3, OptimizeMinutes: 5, RetrySeconds: 10, CooldownMinutes: 3, MinGain: 5, RespectManual: true}
}

func (p SelectionPolicy) Validate() error {
	for _, f := range []struct {
		label           string
		value, min, max int
	}{
		{"自动延迟检测周期（分钟）", p.DelayMinutes, 1, 60},
		{"智能优选周期（分钟）", p.OptimizeMinutes, 1, 60},
		{"故障重试间隔（秒）", p.RetrySeconds, 5, 60},
		{"节点切换冷却（分钟）", p.CooldownMinutes, 0, 30},
		{"最低评分提升（分）", p.MinGain, 0, 30},
	} {
		if f.value < f.min || f.value > f.max {
			return fmt.Errorf("%s应为 %d～%d 的整数", f.label, f.min, f.max)
		}
	}
	return nil
}

func (c AppConfig) Selection(daily bool) (policy SelectionPolicy, enabled, manual bool) {
	if daily {
		return c.DailyRouting, c.AutoOptimizeDaily == nil || *c.AutoOptimizeDaily, c.DailyManualNode != ""
	}
	return c.AIRouting, c.IsAutoOptimizeEnabled(), c.NodeSelectionMode == "manual"
}

func (c *AppConfig) SetManualNode(daily bool, node string) {
	if daily {
		c.DailyManualNode = node
		return
	}
	c.NodeSelectionMode = "auto"
	if node != "" {
		c.NodeSelectionMode = "manual"
	}
	c.ManualNodeName = node
}
