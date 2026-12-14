//go:build ignore

// Command gen-icons writes the brand icon files and the Windows resource objects.
// Run from the repository root: go run scripts/gen-icons.go
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"proxy-box/internal/brandicon"
)

const manifestTemplate = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="ProxyBox" version="%s.0"/>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
    </windowsSettings>
  </application>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
</assembly>
`

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	raw, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		fatal(err)
	}
	version := strings.TrimSpace(string(raw))
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(version) {
		fatal(fmt.Errorf("invalid VERSION %q", version))
	}
	manifest := fmt.Sprintf(manifestTemplate, strings.TrimPrefix(version, "v"))
	for _, dir := range []string{"assets", "ui", filepath.Join("internal", "desktop")} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			fatal(err)
		}
	}
	png1024 := brandicon.Draw(1024)
	png256 := brandicon.Draw(256)
	writePNG(filepath.Join(root, "assets", "icon-1024.png"), png1024)
	writePNG(filepath.Join(root, "assets", "icon-256.png"), png256)
	writePNG(filepath.Join(root, "internal", "desktop", "icon-256.png"), png256)
	writePNG(filepath.Join(root, "ui", "mark.png"), brandicon.Draw(128))

	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	var frames []icoFrame
	for _, size := range sizes {
		img := brandicon.Draw(size)
		var blob []byte
		if size == 256 {
			blob = pngBytes(img)
		} else {
			blob = dibBytes(img)
		}
		frames = append(frames, icoFrame{size: size, data: blob, png: size == 256})
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "icon.ico"), icoBytes(frames), 0644); err != nil {
		fatal(err)
	}
	manifestPath := filepath.Join(root, "assets", "ProxyBox.manifest")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0644); err != nil {
		fatal(err)
	}
	ico, err := os.ReadFile(filepath.Join(root, "assets", "icon.ico"))
	if err != nil {
		fatal(err)
	}
	man, err := os.ReadFile(manifestPath)
	if err != nil {
		fatal(err)
	}
	icons := splitICO(ico)
	if err := os.WriteFile(filepath.Join(root, "rsrc_windows_amd64.syso"), coffResource(0x8664, 0x0003, icons, man), 0644); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rsrc_windows_arm64.syso"), coffResource(0xAA64, 0x0002, icons, man), 0644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	os.Stderr.WriteString(err.Error() + "\n")
	os.Exit(1)
}

func writePNG(path string, img image.Image) {
	if err := os.WriteFile(path, pngBytes(img), 0644); err != nil {
		fatal(err)
	}
}

func pngBytes(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		fatal(err)
	}
	return buf.Bytes()
}

func dibBytes(img *image.NRGBA) []byte {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	xor := w * h * 4
	maskStride := ((w + 31) / 32) * 4
	mask := maskStride * h
	buf := make([]byte, 40+xor+mask)
	binary.LittleEndian.PutUint32(buf[0:], 40)
	binary.LittleEndian.PutUint32(buf[4:], uint32(w))
	binary.LittleEndian.PutUint32(buf[8:], uint32(h*2))
	binary.LittleEndian.PutUint16(buf[12:], 1)
	binary.LittleEndian.PutUint16(buf[14:], 32)
	binary.LittleEndian.PutUint32(buf[20:], uint32(xor))
	for y := 0; y < h; y++ {
		src := (h - 1 - y) * img.Stride
		dst := 40 + y*w*4
		for x := 0; x < w; x++ {
			i := src + x*4
			buf[dst+x*4+0] = img.Pix[i+2]
			buf[dst+x*4+1] = img.Pix[i+1]
			buf[dst+x*4+2] = img.Pix[i+0]
			buf[dst+x*4+3] = img.Pix[i+3]
		}
	}
	return buf
}

type icoFrame struct {
	size int
	data []byte
	png  bool
}

func icoBytes(frames []icoFrame) []byte {
	n := len(frames)
	header := 6 + 16*n
	off := header
	var body []byte
	var dir []byte
	for _, f := range frames {
		dim := byte(f.size)
		if f.size >= 256 {
			dim = 0
		}
		planes, bits := uint16(1), uint16(32)
		entry := make([]byte, 16)
		entry[0] = dim
		entry[1] = dim
		binary.LittleEndian.PutUint16(entry[4:], planes)
		binary.LittleEndian.PutUint16(entry[6:], bits)
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(f.data)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(off))
		dir = append(dir, entry...)
		body = append(body, f.data...)
		off += len(f.data)
	}
	out := make([]byte, 6)
	binary.LittleEndian.PutUint16(out[2:], 1)
	binary.LittleEndian.PutUint16(out[4:], uint16(n))
	return append(append(out, dir...), body...)
}

func splitICO(ico []byte) [][]byte {
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	var out [][]byte
	for i := 0; i < n; i++ {
		ent := ico[6+16*i:]
		size := int(binary.LittleEndian.Uint32(ent[8:]))
		off := int(binary.LittleEndian.Uint32(ent[12:]))
		out = append(out, append([]byte(nil), ico[off:off+size]...))
	}
	return out
}

type leaf struct {
	typ  uint16
	id   uint16
	data []byte
}

func coffResource(machine uint16, relocType uint16, icons [][]byte, manifest []byte) []byte {
	var leaves []leaf
	for i, icon := range icons {
		leaves = append(leaves, leaf{typ: 3, id: uint16(i + 1), data: icon})
	}
	leaves = append(leaves, leaf{typ: 14, id: 1, data: groupIcon(icons)})
	leaves = append(leaves, leaf{typ: 24, id: 1, data: manifest})

	type group struct {
		typ uint16
		ids []int
	}
	var groups []group
	for i, lf := range leaves {
		if len(groups) == 0 || groups[len(groups)-1].typ != lf.typ {
			groups = append(groups, group{typ: lf.typ})
		}
		groups[len(groups)-1].ids = append(groups[len(groups)-1].ids, i)
	}
	dirSize := 16 + 8*len(groups)
	for _, g := range groups {
		dirSize += 16 + 8*len(g.ids)
		dirSize += len(g.ids) * (16 + 8)
		dirSize += len(g.ids) * 16
	}
	blobAt := (dirSize + 7) &^ 7
	raw := make([]byte, blobAt)
	var relocs [][2]uint32
	cursor := blobAt
	putDir := func(at int, ids int) {
		binary.LittleEndian.PutUint16(raw[at+12:], 0)
		binary.LittleEndian.PutUint16(raw[at+14:], uint16(ids))
	}
	root := 0
	putDir(root, len(groups))
	typeAt := 16 + 8*len(groups)
	for gi, g := range groups {
		ent := root + 16 + 8*gi
		binary.LittleEndian.PutUint32(raw[ent:], uint32(g.typ))
		binary.LittleEndian.PutUint32(raw[ent+4:], uint32(typeAt)|0x80000000)
		putDir(typeAt, len(g.ids))
		nameAt := typeAt + 16 + 8*len(g.ids)
		for ni, idx := range g.ids {
			ent := typeAt + 16 + 8*ni
			binary.LittleEndian.PutUint32(raw[ent:], uint32(leaves[idx].id))
			binary.LittleEndian.PutUint32(raw[ent+4:], uint32(nameAt)|0x80000000)
			putDir(nameAt, 1)
			langAt := nameAt + 16 + 8
			binary.LittleEndian.PutUint32(raw[nameAt+16:], 0x0409)
			binary.LittleEndian.PutUint32(raw[nameAt+20:], uint32(langAt))
			binary.LittleEndian.PutUint32(raw[langAt:], uint32(cursor))
			binary.LittleEndian.PutUint32(raw[langAt+4:], uint32(len(leaves[idx].data)))
			relocs = append(relocs, [2]uint32{uint32(langAt), uint32(cursor)})
			raw = append(raw, leaves[idx].data...)
			for len(raw)%8 != 0 {
				raw = append(raw, 0)
			}
			cursor = len(raw)
			nameAt = langAt + 16
		}
		typeAt = nameAt
	}
	return coffObject(machine, relocType, raw, relocs)
}

func groupIcon(icons [][]byte) []byte {
	buf := make([]byte, 6+14*len(icons))
	binary.LittleEndian.PutUint16(buf[2:], 1)
	binary.LittleEndian.PutUint16(buf[4:], uint16(len(icons)))
	for i, data := range icons {
		ent := buf[6+14*i:]
		w, h := iconDims(data)
		if w >= 256 {
			ent[0], ent[1] = 0, 0
		} else {
			ent[0], ent[1] = byte(w), byte(h)
		}
		binary.LittleEndian.PutUint16(ent[4:], 1)
		binary.LittleEndian.PutUint16(ent[6:], 32)
		binary.LittleEndian.PutUint32(ent[8:], uint32(len(data)))
		binary.LittleEndian.PutUint16(ent[12:], uint16(i+1))
	}
	return buf
}

func iconDims(data []byte) (int, int) {
	if len(data) > 24 && data[0] == 0x89 && string(data[1:4]) == "PNG" {
		return int(binary.BigEndian.Uint32(data[16:])), int(binary.BigEndian.Uint32(data[20:]))
	}
	return int(binary.LittleEndian.Uint32(data[4:])), int(binary.LittleEndian.Uint32(data[8:])) / 2
}

func coffObject(machine, relocType uint16, data []byte, relocs [][2]uint32) []byte {
	const (
		fileHeader    = 20
		sectionHeader = 40
		symSize       = 18
		relocSize     = 10
	)
	rawOff := fileHeader + sectionHeader
	for rawOff%4 != 0 {
		rawOff++
	}
	relocOff := rawOff + len(data)
	symOff := relocOff + len(relocs)*relocSize
	buf := make([]byte, symOff+symSize+4)
	binary.LittleEndian.PutUint16(buf[0:], machine)
	binary.LittleEndian.PutUint16(buf[2:], 1)
	binary.LittleEndian.PutUint32(buf[8:], uint32(symOff))
	binary.LittleEndian.PutUint32(buf[12:], 1)
	copy(buf[fileHeader:fileHeader+8], []byte(".rsrc\x00\x00\x00"))
	binary.LittleEndian.PutUint32(buf[fileHeader+8:], uint32(len(data)))
	binary.LittleEndian.PutUint32(buf[fileHeader+16:], uint32(len(data)))
	binary.LittleEndian.PutUint32(buf[fileHeader+20:], uint32(rawOff))
	binary.LittleEndian.PutUint32(buf[fileHeader+24:], uint32(relocOff))
	binary.LittleEndian.PutUint16(buf[fileHeader+32:], uint16(len(relocs)))
	binary.LittleEndian.PutUint32(buf[fileHeader+36:], 0x40000040)
	copy(buf[rawOff:], data)
	for i, rel := range relocs {
		at := relocOff + i*relocSize
		binary.LittleEndian.PutUint32(buf[at:], rel[0])
		binary.LittleEndian.PutUint32(buf[at+4:], 0)
		binary.LittleEndian.PutUint16(buf[at+8:], relocType)
	}
	copy(buf[symOff:symOff+8], []byte(".rsrc\x00\x00\x00"))
	binary.LittleEndian.PutUint16(buf[symOff+12:], 1)
	buf[symOff+16] = 3
	binary.LittleEndian.PutUint32(buf[symOff+symSize:], 4)
	return buf
}
