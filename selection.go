package main

import (
	"context"
	"sync"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

// One per selector. Probes never hold the switch lock, so a manual selection
// can finish even if the previous automatic probe is still in flight.
type channelPicker struct {
	mu         sync.Mutex
	lastSwitch time.Time
}

func (a *appRuntime) picker(group string) *channelPicker {
	if group == core.ProxyGroupName {
		return &a.dailyPicker
	}
	return &a.aiPicker
}

// Each worker owns its schedule. Neither a slow probe nor a retry on one
// channel changes the deadlines or the measurements of the other.
type selectionSchedule struct {
	epoch                  uint64
	url                    string
	probed, picked, failed time.Time
	delays                 map[string]int
}

func (s *selectionSchedule) due(now time.Time, p configstore.SelectionPolicy, canPick bool) (probe, pick bool) {
	if !s.failed.IsZero() {
		if now.Sub(s.failed) < time.Duration(p.RetrySeconds)*time.Second {
			return false, false
		}
		return true, canPick
	}
	probe = s.probed.IsZero() || now.Sub(s.probed) >= time.Duration(p.DelayMinutes)*time.Minute
	pick = canPick && (s.picked.IsZero() || now.Sub(s.picked) >= time.Duration(p.OptimizeMinutes)*time.Minute)
	return
}

func (a *appRuntime) watchSelection(ctx context.Context, group string) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var s selectionSchedule
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !a.core.Status().Running {
				s = selectionSchedule{}
				continue
			}
			cfg, err := configstore.LoadConfig()
			if err != nil {
				continue
			}
			a.runSelection(ctx, group, &s, cfg, time.Now)
		}
	}
}

func (a *appRuntime) runSelection(ctx context.Context, group string, s *selectionSchedule, cfg configstore.AppConfig, now func() time.Time) {
	epoch := a.routingEpoch.Load()
	if epoch != s.epoch || cfg.DelayTestURL != s.url {
		*s = selectionSchedule{epoch: epoch, url: cfg.DelayTestURL}
	}
	policy, enabled, manual := cfg.Selection(group == core.ProxyGroupName)
	canPick := enabled && !(manual && policy.RespectManual)
	if !canPick {
		s.picked = time.Time{}
	}
	probe, pick := s.due(now(), policy, canPick)
	if probe {
		mc, err := a.controller()
		if err != nil {
			s.failed = now()
			return
		}
		mc.SetDelayTestURL(cfg.DelayTestURL)
		delays, healthy, err := mc.ProbeChannel(ctx, group)
		if ctx.Err() != nil || epoch != a.routingEpoch.Load() {
			return
		}
		if err != nil {
			s.failed = now()
			return
		}
		s.probed = now()
		s.delays = delays
		if a.hub != nil && delays != nil {
			a.hub.broadcast(sseEvent{Type: "latency"})
		}
		if !healthy {
			// Confirm a failure on the configured retry interval before failover.
			retry := !s.failed.IsZero()
			s.failed = now()
			if !retry || !canPick || len(delays) == 0 {
				return
			}
		} else {
			s.failed = time.Time{}
		}
	}
	if !pick || len(s.delays) == 0 || ctx.Err() != nil {
		return
	}
	// Recheck the saved switches and manual lock after network I/O.
	result, err := a.pickWithDelays(ctx, group, true, false, s.delays)
	if err != nil {
		s.failed = now()
		return
	}
	s.picked = now()
	s.failed = time.Time{}
	if result.Switched && a.hub != nil {
		label := "专属通道"
		if group == core.ProxyGroupName {
			label = "日常代理"
		}
		a.hub.broadcast(sseEvent{Type: "sync", Reason: label + "已优选 " + result.Message, ShouldDiag: true})
	}
}
