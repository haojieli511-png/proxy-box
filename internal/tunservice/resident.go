package tunservice

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

var errTokenMissing = errors.New("tun token missing")

// ServiceErrFile is the elevated helper's last install or uninstall error.
const ServiceErrFile = "tun-service.err"

// RunForeground listens on 127.0.0.1 until the process is killed.
func RunForeground(coreDir string) error {
	if coreDir == "" {
		return errors.New("core dir is empty")
	}
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		return err
	}
	// Installation recorded the desktop user. A system daemon must not
	// overwrite that identity before publishing its address.
	token, err := loadOrCreateToken(filepath.Join(coreDir, "tun-token"))
	if err != nil {
		return err
	}
	srv, err := Listen(Options{Token: token, AuthorizedRoots: DefaultRoots(coreDir), StateDir: coreDir})
	if err != nil {
		return err
	}
	defer srv.Close()
	select {}
}

func loadOrCreateToken(path string) ([]byte, error) {
	token, err := os.ReadFile(path)
	if err == nil && len(token) == 32 {
		return token, nil
	}
	token = make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := WriteTokenFile(path, token); err != nil {
		return nil, err
	}
	return token, nil
}
