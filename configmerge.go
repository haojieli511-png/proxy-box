package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"proxy-box/internal/configstore"
	"proxy-box/internal/speedtest"
)

func handleSaveConfig(rw http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(rw, err)
		return
	}
	// Merge under the store lock so saving settings cannot overwrite a
	// concurrent manual node selection or a routing rule.
	merge := func(current *configstore.AppConfig) error {
		merged, err := mergeAppConfig(*current, body)
		if err == nil {
			*current = merged
		}
		return err
	}
	err = configstore.UpdateConfig(merge)
	if errors.Is(err, configstore.ErrConfigCorrupt) {
		// Explicit saves can still recover a corrupt file with a backup.
		current, _ := configstore.LoadConfig()
		if err = merge(&current); err == nil {
			err = configstore.SaveConfig(current)
		}
	}
	if err != nil {
		writeErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

// mergeAppConfig copies current and replaces only fields present in body.
func mergeAppConfig(current configstore.AppConfig, body []byte) (configstore.AppConfig, error) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return current, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return current, err
	}
	out := current
	out.AutoOptimizeNode = configstore.BoolPtr(current.IsAutoOptimizeEnabled())
	out.AutoOptimizeDaily = configstore.BoolPtr(current.AutoOptimizeDaily == nil || *current.AutoOptimizeDaily)
	if out.DailyRouting == (configstore.SelectionPolicy{}) {
		out.DailyRouting = configstore.DefaultSelectionPolicy()
	}
	if out.AIRouting == (configstore.SelectionPolicy{}) {
		out.AIRouting = configstore.DefaultSelectionPolicy()
	}
	fields := []struct {
		key string
		dst any
	}{
		{"customCursorExe", &out.CustomCursorExe},
		{"customAntigravityExe", &out.CustomAntigravityExe},
		{"customCodexExe", &out.CustomCodexExe},
		{"syncUserEnv", &out.SyncUserEnv},
		{"minimizeToTray", &out.MinimizeToTray},
		{"autoOptimizeNode", &out.AutoOptimizeNode},
		{"autoOptimizeDaily", &out.AutoOptimizeDaily},
		{"dailyRouting", &out.DailyRouting},
		{"aiRouting", &out.AIRouting},
		{"autoSyncOnChange", &out.AutoSyncOnChange},
		{"nodeSelectionMode", &out.NodeSelectionMode},
		{"manualNodeName", &out.ManualNodeName},
		{"managedApps", &out.ManagedApps},
		{"delayTestURL", &out.DelayTestURL},
		{"speedTestURL", &out.SpeedTestURL},
		{"speedTestMaxMB", &out.SpeedTestMaxMB},
	}
	for _, field := range fields {
		rawValue, ok := raw[field.key]
		if !ok {
			continue
		}
		if err := json.Unmarshal(rawValue, field.dst); err != nil {
			return current, err
		}
	}
	if err := out.DailyRouting.Validate(); err != nil {
		return current, err
	}
	if err := out.AIRouting.Validate(); err != nil {
		return current, err
	}
	if _, ok := raw["speedTestMaxMB"]; ok {
		if _, err := speedtest.DownloadLimit(out.SpeedTestMaxMB); err != nil {
			return current, err
		}
	}
	return out, nil
}
