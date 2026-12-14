package tunservice

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// loopbackClient never consults HTTP_PROXY. The helper listens on 127.0.0.1.
var loopbackClient = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &http.Transport{Proxy: nil},
}

// Client calls a running helper.
type Client struct {
	BaseURL string
	Token   []byte
}

func (c Client) Start(ctx context.Context, binaryPath, coreDir string, ownerPID int) error {
	return c.post(ctx, "/v1/start", map[string]any{
		"binaryPath": binaryPath,
		"coreDir":    coreDir,
		"ownerPID":   ownerPID,
	})
}

func (c Client) Stop(ctx context.Context) error {
	return c.post(ctx, "/v1/stop", map[string]any{})
}

func (c Client) Running(ctx context.Context) (bool, error) {
	if c.BaseURL == "" || len(c.Token) != 32 {
		return false, ErrNotReady
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+trimHTTP(c.BaseURL)+"/v1/status", nil)
	if err != nil {
		return false, err
	}
	req.Header.Set(tokenHeader, hex.EncodeToString(c.Token))
	resp, err := loopbackClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return false, ErrBadToken
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("tun status http %d", resp.StatusCode)
	}
	var body struct {
		Running *bool `json:"running"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return false, err
	}
	if body.Running == nil {
		return false, fmt.Errorf("missing tun status")
	}
	return *body.Running, nil
}

func bytesTrim(msg []byte) string {
	return string(msg)
}

func (c Client) post(ctx context.Context, path string, body any) error {
	if c.BaseURL == "" || len(c.Token) != 32 {
		return ErrNotReady
	}
	raw, _ := json.Marshal(body)
	req, err := httpNew(ctx, trimHTTP(c.BaseURL)+path, raw)
	if err != nil {
		return err
	}
	req.Header.Set(tokenHeader, hex.EncodeToString(c.Token))
	resp, err := loopbackClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrBadToken
	}
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 240))
		return fmt.Errorf("%w: %s %s", ErrDenied, resp.Status, bytesTrim(msg))
	}
	return nil
}
