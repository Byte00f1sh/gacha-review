package bench

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/rwcarlsen/goexif/exif"
)

var promptKeys = []string{"prompt", "Prompt", "Description", "parameters", "Comment", "comment", "UserComment"}

// ExtractPrompt reads embedded text when a file has it. Many GPT Image
// downloads have none; an empty string is the normal result.
func ExtractPrompt(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var s string
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		s, _ = extractPNG(f)
	case ".jpg", ".jpeg":
		s = exifPrompt(f)
	case ".webp":
		s, _ = extractWebP(f)
	default:
		return ""
	}
	return limitPrompt(s)
}

func DecodeSize(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func limitPrompt(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))
	if len(s) > 20000 {
		s = s[:20000]
	}
	return s
}

func extractPNG(r io.Reader) (string, error) {
	sig := make([]byte, 8)
	if _, err := io.ReadFull(r, sig); err != nil {
		return "", err
	}
	if !bytes.Equal(sig, []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return "", nil
	}
	texts := map[string]string{}
	for {
		var hdr [8]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			break
		}
		n := binary.BigEndian.Uint32(hdr[0:4])
		typ := string(hdr[4:8])
		if n > 8<<20 {
			return pickPrompt(texts), nil
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(r, data); err != nil {
			break
		}
		if _, err := io.CopyN(io.Discard, r, 4); err != nil {
			break
		}
		switch typ {
		case "tEXt":
			if k, v, ok := splitNUL(data); ok {
				texts[k] = asText([]byte(v))
			}
		case "iTXt":
			if k, v, ok := parseITXt(data); ok {
				texts[k] = v
			}
		case "zTXt":
			if k, v, ok := parseZTXt(data); ok {
				texts[k] = v
			}
		case "IEND":
			return pickPrompt(texts), nil
		}
	}
	return pickPrompt(texts), nil
}

func splitNUL(data []byte) (string, string, bool) {
	k, v, ok := bytes.Cut(data, []byte{0})
	if !ok || len(k) == 0 {
		return "", "", false
	}
	return string(k), string(v), true
}

func parseITXt(data []byte) (string, string, bool) {
	k, rest, ok := bytes.Cut(data, []byte{0})
	if !ok || len(rest) < 2 {
		return "", "", false
	}
	flag := rest[0]
	rest = rest[2:]
	_, rest, ok = bytes.Cut(rest, []byte{0})
	if !ok {
		return "", "", false
	}
	_, text, ok := bytes.Cut(rest, []byte{0})
	if !ok {
		return "", "", false
	}
	if flag == 1 {
		zr, err := zlib.NewReader(bytes.NewReader(text))
		if err != nil {
			return "", "", false
		}
		defer zr.Close()
		text, err = io.ReadAll(io.LimitReader(zr, 1<<20))
		if err != nil {
			return "", "", false
		}
	}
	return string(k), asText(text), true
}

func parseZTXt(data []byte) (string, string, bool) {
	k, rest, ok := bytes.Cut(data, []byte{0})
	if !ok || len(rest) < 2 {
		return "", "", false
	}
	zr, err := zlib.NewReader(bytes.NewReader(rest[1:]))
	if err != nil {
		return "", "", false
	}
	defer zr.Close()
	text, err := io.ReadAll(io.LimitReader(zr, 1<<20))
	if err != nil {
		return "", "", false
	}
	return string(k), asText(text), true
}

func asText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func pickPrompt(m map[string]string) string {
	for _, k := range promptKeys {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	return ""
}

func extractWebP(r io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, 32<<20))
	if err != nil || len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return "", nil
	}
	off := 12
	for off+8 <= len(b) {
		tag := string(b[off : off+4])
		sz := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		off += 8
		if sz < 0 || off+sz > len(b) {
			break
		}
		data := b[off : off+sz]
		if tag == "EXIF" {
			return exifPrompt(bytes.NewReader(data)), nil
		}
		off += sz
		if sz%2 == 1 {
			off++
		}
	}
	return "", nil
}

func exifPrompt(r io.Reader) string {
	x, err := exif.Decode(r)
	if err != nil {
		return ""
	}
	for _, name := range []exif.FieldName{exif.ImageDescription, exif.UserComment} {
		tag, err := x.Get(name)
		if err != nil {
			continue
		}
		if s := cleanEXIF(tag.String()); s != "" {
			return s
		}
	}
	return ""
}

func cleanEXIF(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"`)
	s = strings.TrimSpace(s)
	for _, p := range []string{"ASCII\x00\x00\x00", "UNICODE\x00", "charset=Ascii "} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.TrimSpace(s)
}
