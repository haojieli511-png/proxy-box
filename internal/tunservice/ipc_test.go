package tunservice

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestIPCAuthAndPathGuards(t *testing.T) {
	root := t.TempDir()
	coreDir := filepath.Join(root, "core")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := buildSleeper(t, coreDir)
	sum := fileSum(t, bin)
	token := bytes32(7)
	srv, err := Listen(Options{
		Token:           token,
		AuthorizedRoots: []string{root},
		TrustedHashes:   []string{sum},
		WatchInterval:   20 * time.Millisecond,
		Grace:           40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	if err := ValidateLaunch(bin, coreDir, []string{root}, []string{sum}); err != nil {
		t.Fatalf("validate %v bin %s core %s root %s", err, bin, coreDir, root)
	}
	client := Client{BaseURL: srv.Addr(), Token: token}
	ctx := context.Background()
	if err := (Client{BaseURL: srv.Addr(), Token: bytes32(1)}).Start(ctx, bin, coreDir, os.Getpid()); err != ErrBadToken {
		t.Fatalf("bad token %v", err)
	}
	outside := filepath.Join(t.TempDir(), BinaryName())
	if err := os.WriteFile(outside, []byte("nope"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx, outside, coreDir, os.Getpid()); err == nil {
		t.Fatal("outside binary accepted")
	}
	if err := client.Start(ctx, filepath.Join(coreDir, "..", "evil", BinaryName()), coreDir, os.Getpid()); err == nil {
		t.Fatal("traversal accepted")
	}
	evil := filepath.Join(coreDir, "not-mihomo")
	if err := os.WriteFile(evil, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx, evil, coreDir, os.Getpid()); err == nil {
		t.Fatal("wrong name accepted")
	}
	// When the child exits but the owner remains alive, the helper must
	// clear the finished command before the next launch.
	if err := client.Start(ctx, bin, coreDir, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	child := srv.cmd
	srv.mu.Unlock()
	if child == nil {
		t.Fatal("missing child")
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(3 * time.Second); ; {
		running, err := client.Running(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !running {
			break
		}
		if time.Now().After(until) {
			t.Fatal("helper still reports exited child")
		}
		time.Sleep(20 * time.Millisecond)
	}
	owner := startOwner(t)
	if err := client.Start(ctx, bin, coreDir, owner); err != nil {
		t.Fatalf("start %v", err)
	}
	stopOwner(t, owner)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		running, err := client.Running(ctx)
		if err == nil && !running {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("watchdog left mihomo running")
}

func TestTokenFileIsOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := WriteTokenFile(path, bytes32(3)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
}

func buildSleeper(t *testing.T, coreDir string) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "sleep.go")
	body := "package main\nimport \"time\"\nfunc main(){ time.Sleep(time.Hour) }\n"
	if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(coreDir, BinaryName())
	cmd := exec.Command("go", "build", "-o", out, src)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return out
}

func fileSum(t *testing.T, path string) string {
	t.Helper()
	sum, err := fileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func bytes32(fill byte) []byte {
	buf := make([]byte, 32)
	for i := range buf {
		buf[i] = fill
	}
	return buf
}

func startOwner(t *testing.T) int {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "ping -n 30 127.0.0.1 >nul")
	} else {
		cmd = exec.Command("sleep", "30")
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd.Process.Pid
}

func stopOwner(t *testing.T, pid int) {
	t.Helper()
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	_ = proc.Kill()
	_, _ = proc.Wait()
}
