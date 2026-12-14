package tunservice

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

const (
	DefaultWatchInterval = 5 * time.Second
	DefaultGrace         = 3 * time.Second
	tokenHeader          = "X-ProxyBox-Service-Token"
)

// Options configures a loopback IPC server.
type Options struct {
	Token           []byte
	AuthorizedRoots []string
	TrustedHashes   []string
	WatchInterval   time.Duration
	Grace           time.Duration
	StateDir        string
}

// Server is the local TUN helper. It only starts mihomo after the checks in ValidateLaunch.
type Server struct {
	opt    Options
	ln     net.Listener
	http   *http.Server
	mu     sync.Mutex
	cmd    *exec.Cmd
	owner  int
	missed time.Time
	done   chan struct{}
}

// Listen starts a 127.0.0.1 server.
func Listen(opt Options) (*Server, error) {
	if len(opt.Token) != 32 {
		return nil, errors.New("tun token must be 32 bytes")
	}
	if opt.WatchInterval <= 0 {
		opt.WatchInterval = DefaultWatchInterval
	}
	if opt.Grace <= 0 {
		opt.Grace = DefaultGrace
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{opt: opt, ln: ln, done: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/start", s.handleStart)
	mux.HandleFunc("/v1/stop", s.handleStop)
	mux.HandleFunc("/v1/status", s.handleStatus)
	s.http = &http.Server{Handler: mux}
	if opt.StateDir != "" {
		if err := WriteTokenFile(filepath.Join(opt.StateDir, "tun-addr"), []byte(ln.Addr().String())); err != nil {
			_ = ln.Close()
			return nil, err
		}
	}
	go s.http.Serve(ln)
	go s.watch()
	return s, nil
}

func (s *Server) Addr() string {
	if s == nil || s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	select {
	case <-s.done:
	default:
		close(s.done)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.http.Shutdown(ctx)
	s.killCore()
	return nil
}

func (s *Server) authorized(r *http.Request) bool {
	raw, err := hex.DecodeString(r.Header.Get(tokenHeader))
	if err != nil || len(raw) != len(s.opt.Token) {
		subtle.ConstantTimeCompare(s.opt.Token, s.opt.Token)
		return false
	}
	return subtle.ConstantTimeCompare(raw, s.opt.Token) == 1
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.authorized(r) {
		http.Error(w, "denied", http.StatusUnauthorized)
		return
	}
	var req struct {
		BinaryPath string `json:"binaryPath"`
		CoreDir    string `json:"coreDir"`
		OwnerPID   int    `json:"ownerPID"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := ValidateLaunch(req.BinaryPath, req.CoreDir, s.opt.AuthorizedRoots, s.opt.TrustedHashes); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if req.OwnerPID <= 0 || !processAlive(req.OwnerPID) {
		http.Error(w, "owner is not running", http.StatusForbidden)
		return
	}
	cmd, logf, err := commandForCore(req.BinaryPath, req.CoreDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if err := cmd.Start(); err != nil {
		if logf != nil {
			_ = logf.Close()
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	s.mu.Lock()
	old := s.cmd
	s.cmd = cmd
	s.owner = req.OwnerPID
	s.missed = time.Time{}
	s.mu.Unlock()
	if old != nil && old.Process != nil {
		_ = old.Process.Kill()
	}
	go func() {
		_ = cmd.Wait()
		s.mu.Lock()
		if s.cmd == cmd {
			s.cmd = nil
			s.owner = 0
			s.missed = time.Time{}
		}
		s.mu.Unlock()
		if logf != nil {
			_ = logf.Close()
		}
	}()
	writeJSON(w, map[string]any{"ok": true, "pid": cmd.Process.Pid})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.authorized(r) {
		http.Error(w, "denied", http.StatusUnauthorized)
		return
	}
	s.killCore()
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !s.authorized(r) {
		http.Error(w, "denied", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	running := s.cmd != nil && s.cmd.Process != nil
	pid := 0
	if s.cmd != nil && s.cmd.Process != nil {
		pid = s.cmd.Process.Pid
	}
	s.mu.Unlock()
	writeJSON(w, map[string]any{"running": running, "pid": pid})
}

func (s *Server) killCore() {
	s.mu.Lock()
	cmd := s.cmd
	s.cmd = nil
	s.owner = 0
	s.missed = time.Time{}
	s.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (s *Server) watch() {
	tick := time.NewTicker(s.opt.WatchInterval)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case now := <-tick.C:
			s.mu.Lock()
			owner := s.owner
			cmd := s.cmd
			missed := s.missed
			if owner > 0 && cmd != nil && !processAlive(owner) {
				if missed.IsZero() {
					s.missed = now
					missed = now
				}
				if now.Sub(missed) >= s.opt.Grace {
					s.mu.Unlock()
					s.killCore()
					continue
				}
			} else {
				s.missed = time.Time{}
			}
			s.mu.Unlock()
		}
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
