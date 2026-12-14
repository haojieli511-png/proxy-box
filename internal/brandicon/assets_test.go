package brandicon

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}

func TestIconFiles(t *testing.T) {
	root := repoRoot(t)
	checkPNG(t, filepath.Join(root, "assets", "icon-1024.png"), 1024)
	checkPNG(t, filepath.Join(root, "assets", "icon-256.png"), 256)
	checkPNG(t, filepath.Join(root, "internal", "desktop", "icon-256.png"), 256)
	checkPNG(t, filepath.Join(root, "ui", "mark.png"), 128)
	ico, err := os.ReadFile(filepath.Join(root, "assets", "icon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		t.Fatal("not an icon")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:6]))
	want := []byte{16, 24, 32, 48, 64, 128, 0}
	if n != len(want) {
		t.Fatalf("frames %d", n)
	}
	var frames [][]byte
	for i, dim := range want {
		entry := ico[6+16*i:]
		offset := binary.LittleEndian.Uint32(entry[12:])
		length := binary.LittleEndian.Uint32(entry[8:])
		frames = append(frames, ico[offset:offset+length])
		got := entry[0]
		if got != dim {
			t.Fatalf("frame %d dim %d want %d", i, got, dim)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(root, "assets", "ProxyBox.manifest"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(manifest, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("manifest has a BOM")
	}
	version, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	identity := `name="ProxyBox" version="` + strings.TrimPrefix(strings.TrimSpace(string(version)), "v") + `.0"`
	text := string(manifest)
	for _, needle := range []string{identity, "PerMonitorV2", "true/pm", "asInvoker", "Microsoft.Windows.Common-Controls", "6.0.0.0"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("manifest missing %s", needle)
		}
	}
	checkSyso(t, filepath.Join(root, "rsrc_windows_amd64.syso"), 0x8664, frames)
	checkSyso(t, filepath.Join(root, "rsrc_windows_arm64.syso"), 0xAA64, frames)
}

func checkPNG(t *testing.T, path string, size int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != size || cfg.Height != size {
		t.Fatalf("%s is %dx%d", path, cfg.Width, cfg.Height)
	}
}

func checkSyso(t *testing.T, path string, machine uint16, frames [][]byte) {
	t.Helper()
	f, err := pe.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Machine != machine {
		t.Fatalf("%s machine %#x", path, f.Machine)
	}
	found := false
	for _, sect := range f.Sections {
		if sect.Name == ".rsrc" {
			found = true
			data, err := sect.Data()
			if err != nil || len(data) < 16 {
				t.Fatalf("%s rsrc %v", path, err)
			}
			for i, frame := range frames {
				if !bytes.Contains(data, frame) {
					t.Fatalf("%s has stale icon frame %d", path, i)
				}
			}
		}
	}
	if !found {
		t.Fatalf("%s has no .rsrc", path)
	}
}
