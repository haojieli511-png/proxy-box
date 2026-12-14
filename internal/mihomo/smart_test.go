package mihomo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRankingAndCooldown(t *testing.T) {
	var stable, bad proxyItem
	json.Unmarshal([]byte(`{"history":[{"delay":90},{"delay":93},{"delay":94},{"delay":95}]}`), &stable)
	json.Unmarshal([]byte(`{"history":[{"delay":1000},{"delay":0},{"delay":0},{"delay":0}]}`), &bad)
	opt := PickOptions{Group: AIGroupName}
	if rankNode("A", stable, 96, opt).Score <= rankNode("B", bad, 32, opt).Score {
		t.Fatal("unstable node won")
	}
	daily := PickOptions{Group: "PROXY", Speed: map[string]float64{"A": 25, "B": .2}}
	if rankNode("A", stable, 110, daily).Score <= rankNode("B", stable, 90, daily).Score {
		t.Fatal("speed ignored")
	}
	ranks := []Rank{{Name: "best", Score: 80}, {Name: "current", Score: 72}}
	opt.Automatic = true
	opt.Cooldown = 3 * time.Minute
	opt.MinGain = 5
	opt.LastSwitch = time.Now()
	if v, _ := winner(ranks, "current", opt); v.Name != "current" {
		t.Fatal("cooldown ignored")
	}
	if v, _ := winner(ranks, "failed", opt); v.Name != "best" {
		t.Fatal("failure must bypass cooldown")
	}
	opt.LastSwitch = time.Time{}
	ranks[1].Score = 78
	if v, _ := winner(ranks, "current", opt); v.Name != "current" {
		t.Fatal("switched without meaningful gain")
	}
}

func TestSmartRoutingConfirmation(t *testing.T) {
	for _, mode := range []string{"refuse", "stale", "ok", "check", "daily"} {
		t.Run(mode, func(t *testing.T) {
			group := "PROXY"
			if mode != "daily" {
				group = AIGroupName
			}
			selected := "SG"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/proxies":
					json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{group: map[string]any{"name": group, "type": "Selector", "now": selected, "all": []string{"DIRECT", "HK", "JP", "SG"}}, "HK": map[string]string{"name": "HK"}, "JP": map[string]string{"name": "JP"}, "SG": map[string]string{"name": "SG"}, "DIRECT": map[string]string{"name": "DIRECT"}}})
				case strings.HasPrefix(r.URL.Path, "/group/"):
					json.NewEncoder(w).Encode(map[string]int{"DIRECT": 1, "HK": 5, "JP": 40, "SG": 200})
				case strings.HasSuffix(r.URL.Path, "/delay"):
					if mode != "check" || r.URL.Query().Get("url") != "https://api.openai.com/" {
						t.Error("unexpected probe")
					}
					if strings.Contains(r.URL.Path, "SG") {
						json.NewEncoder(w).Encode(map[string]int{"delay": 150})
					} else {
						http.Error(w, "", 504)
					}
				case r.Method == "PUT":
					if r.URL.Path != "/proxies/"+group {
						t.Error("wrong selector")
					}
					if mode == "refuse" {
						http.Error(w, "", 500)
						return
					}
					var data struct{ Name string }
					json.NewDecoder(r.Body).Decode(&data)
					if mode != "stale" {
						selected = data.Name
					}
					w.WriteHeader(204)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			result, err := NewClient(srv.URL, "").Optimize(t.Context(), PickOptions{Group: group, CheckService: mode == "check"})
			if mode == "refuse" || mode == "stale" {
				if err == nil {
					t.Fatalf("false success %+v", result)
				}
				return
			}
			want := map[string]string{"daily": "HK", "check": "SG", "ok": "JP"}[mode]
			if err != nil || result.SelectedNode != want || selected != want {
				t.Fatalf("got %+v err=%v selected=%q", result, err, selected)
			}
		})
	}
}

func TestIndependentSwitchThresholdsAndZeroValues(t *testing.T) {
	ranks := []Rank{{Name: "best", Score: 80.1}, {Name: "current", Score: 75.1}}
	opt := PickOptions{Automatic: true, LastSwitch: time.Now().Add(-time.Minute), Cooldown: 2 * time.Minute, MinGain: 5}
	if got, _ := winner(ranks, "current", opt); got.Name != "current" {
		t.Fatal("ignored custom cooldown")
	}
	opt.Cooldown = 0
	if got, _ := winner(ranks, "current", opt); got.Name != "best" {
		t.Fatal("exact improvement or zero cooldown blocked")
	}
	opt.MinGain = 6
	if got, _ := winner(ranks, "current", opt); got.Name != "current" {
		t.Fatal("ignored custom minimum gain")
	}
	opt.MinGain = 0
	if got, _ := winner(ranks, "current", opt); got.Name != "best" {
		t.Fatal("zero threshold should allow switching")
	}
	opt.Automatic = false
	opt.MinGain = 30
	opt.Cooldown = 30 * time.Minute
	if got, _ := winner(ranks, "current", opt); got.Name != "best" {
		t.Fatal("user-requested pick should bypass thresholds")
	}
}
