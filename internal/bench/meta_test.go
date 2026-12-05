package bench

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractPNGPrompt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.png")
	writeSolidPNG(t, path, 12, 8, color.NRGBA{R: 20, G: 80, B: 40, A: 255})
	if err := insertTextChunk(path, "prompt", "ink wash cat"); err != nil {
		t.Fatal(err)
	}
	if got := ExtractPrompt(path); got != "ink wash cat" {
		t.Fatalf("prompt %q", got)
	}
	w, h := DecodeSize(path)
	if w != 12 || h != 8 {
		t.Fatalf("size %d %d", w, h)
	}
	plain := filepath.Join(dir, "b.png")
	writeSolidPNG(t, plain, 4, 4, color.NRGBA{A: 255, R: 1})
	if got := ExtractPrompt(plain); got != "" {
		t.Fatalf("expected empty prompt, got %q", got)
	}
}

func writeSolidPNG(t *testing.T, path string, w, h int, c color.NRGBA) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func insertTextChunk(path, key, val string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	marker := []byte{0, 0, 0, 0, 'I', 'E', 'N', 'D'}
	i := bytes.Index(b, marker)
	if i < 0 {
		return os.ErrNotExist
	}
	data := append(append([]byte(key), 0), []byte(val)...)
	payload := append([]byte("tEXt"), data...)
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.Write(payload)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(payload))
	out := append(append(append([]byte{}, b[:i]...), buf.Bytes()...), b[i:]...)
	return os.WriteFile(path, out, 0o644)
}
