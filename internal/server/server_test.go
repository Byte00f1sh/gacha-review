package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"gacha-bench/internal/bench"
)

func TestReviewFlowDoesNotTouchSourceFiles(t *testing.T) {
	src := t.TempDir()
	outside := t.TempDir()
	aPath := filepath.Join(src, "keep.png")
	bPath := filepath.Join(src, "miss.png")
	secret := filepath.Join(outside, "secret.png")
	writePNG(t, aPath, color.NRGBA{R: 180, G: 40, B: 30, A: 255}, "a cat in ink")
	writePNG(t, bPath, color.NRGBA{R: 20, G: 40, B: 180, A: 255}, "")
	writePNG(t, secret, color.NRGBA{R: 1, G: 2, B: 3, A: 255}, "SECRET_MARKER_DO_NOT_LEAK")
	if err := os.Symlink(secret, filepath.Join(src, "linked.png")); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	beforeSrc := snapshot(t, src)
	beforeOut := snapshot(t, outside)
	beforeProj := snapshot(t, proj)

	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "s3cret" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if r.FormValue("album") != "demo" {
			http.Error(w, "album", 400)
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		defer f.Close()
		buf, _ := io.ReadAll(f)
		if len(buf) < 8 || string(buf[:4]) != "\x89PNG" {
			http.Error(w, "not png", 400)
			return
		}
		fmt.Fprint(w, `{"data":{"url":"https://img.example/keep.png"}}`)
	}))
	defer host.Close()

	ts, app := startApp(t)
	pid := createProject(t, ts.URL, "回看", proj)
	postOK(t, ts.URL+"/api/sources", fmt.Sprintf(`{"path":%s,"project_id":%d}`, jsonString(src), pid))
	app.ScanNow(context.Background())

	list := getJSON(t, ts.URL+"/api/images?status=unreviewed&limit=50")
	items := list["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("indexed %d images, want 2 (symlink must be skipped)", len(items))
	}
	var keepID, missID float64
	for _, raw := range items {
		it := raw.(map[string]any)
		name := it["filename"].(string)
		if name == "linked.png" {
			t.Fatal("indexed symlink that leaves the source")
		}
		switch name {
		case "keep.png":
			keepID = it["id"].(float64)
		case "miss.png":
			missID = it["id"].(float64)
		default:
			t.Fatalf("unexpected file %s", name)
		}
	}
	detail := getJSON(t, fmt.Sprintf("%s/api/images/%d", ts.URL, int(keepID)))
	if p, _ := detail["prompt"].(string); !strings.Contains(p, "a cat in ink") {
		t.Fatalf("prompt %v", detail["prompt"])
	}
	for k := range detail {
		if strings.Contains(strings.ToLower(k), "share") {
			t.Fatalf("image payload includes %s", k)
		}
	}

	postOK(t, ts.URL+"/api/images/status", fmt.Sprintf(`{"ids":[%d],"status":"archived"}`, int(keepID)))
	postOK(t, ts.URL+"/api/images/status", fmt.Sprintf(`{"ids":[%d],"status":"rejected"}`, int(missID)))
	app.ScanNow(context.Background())

	archived := getJSON(t, ts.URL+"/api/images?status=archived")
	archItems := archived["items"].([]any)
	if len(archItems) != 1 || archItems[0].(map[string]any)["filename"] != "keep.png" {
		t.Fatalf("archive queue %#v", archived)
	}
	rejected := getJSON(t, ts.URL+"/api/images?status=rejected")
	if len(rejected["items"].([]any)) != 1 {
		t.Fatalf("reject queue %#v", rejected)
	}

	cfg := map[string]any{
		"mode": "http",
		"name": "test",
		"http": map[string]any{
			"upload_url": host.URL + "/up",
			"file_field": "file",
			"url_path":   "data.url",
			"headers":    []map[string]string{{"key": "X-Token", "value": "s3cret"}},
			"fields":     []map[string]string{{"key": "album", "value": "demo"}},
		},
		"s3": map[string]any{"region": "us-east-1", "path_style": true},
	}
	body, _ := json.Marshal(cfg)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/settings/host", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("save host %d", res.StatusCode)
	}
	shared := postJSON(t, fmt.Sprintf("%s/api/images/%d/share", ts.URL, int(keepID)), `{}`)
	if shared["url"] != "https://img.example/keep.png" {
		t.Fatalf("share %#v", shared)
	}
	again := getJSON(t, fmt.Sprintf("%s/api/images/%d", ts.URL, int(keepID)))
	if again["status"] != "archived" {
		t.Fatalf("share changed status to %v", again["status"])
	}
	shares := getJSON(t, ts.URL+"/api/shares")
	if int(shares["total"].(float64)) != 1 {
		t.Fatalf("shares %#v", shares)
	}

	if got := snapshot(t, src); !sameSnap(beforeSrc, got) {
		t.Fatalf("source files changed\nbefore %#v\nafter  %#v", beforeSrc, got)
	}
	if got := snapshot(t, outside); !sameSnap(beforeOut, got) {
		t.Fatalf("outside files changed")
	}
	if got := snapshot(t, proj); !sameSnap(beforeProj, got) {
		t.Fatalf("project directory changed before export\nbefore %#v\nafter %#v", beforeProj, got)
	}

	if err := os.Remove(bPath); err != nil {
		t.Fatal(err)
	}
	app.ScanNow(context.Background())
	sum := getJSON(t, ts.URL+"/api/summary")
	if int(sum["missing"].(float64)) < 1 {
		t.Fatalf("expected a missing index entry, summary %#v", sum)
	}
	digest := sha256.Sum256(mustRead(t, aPath))
	if !strings.HasPrefix(beforeSrc["keep.png"], hex.EncodeToString(digest[:])) {
		t.Fatal("keep.png content changed")
	}
	cleared := postJSON(t, ts.URL+"/api/images/clear-missing", "")
	if int(cleared["cleared"].(float64)) < 1 {
		t.Fatalf("cleared %#v", cleared)
	}
	if _, err := os.Stat(aPath); err != nil {
		t.Fatal("clearing the index removed the remaining file")
	}
	srcRes, err := http.Get(ts.URL + "/api/sources")
	if err != nil {
		t.Fatal(err)
	}
	var sources []map[string]any
	if err := json.NewDecoder(srcRes.Body).Decode(&sources); err != nil {
		srcRes.Body.Close()
		t.Fatal(err)
	}
	srcRes.Body.Close()
	if len(sources) != 1 {
		t.Fatalf("sources %#v", sources)
	}
	delRes, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/sources/%d", ts.URL, int(sources[0]["id"].(float64))), nil)
	if err != nil {
		t.Fatal(err)
	}
	delHTTP, err := http.DefaultClient.Do(delRes)
	if err != nil {
		t.Fatal(err)
	}
	delHTTP.Body.Close()
	if delHTTP.StatusCode != 200 {
		t.Fatalf("delete source %d", delHTTP.StatusCode)
	}
	if _, err := os.Stat(aPath); err != nil {
		t.Fatal("removing a source deleted the file")
	}
	afterShares := getJSON(t, ts.URL+"/api/shares")
	row := afterShares["items"].([]any)[0].(map[string]any)
	if row["url"] != "https://img.example/keep.png" {
		t.Fatalf("share lost: %#v", row)
	}
	if id, ok := row["image_id"].(float64); ok && id != 0 {
		t.Fatalf("share still points at a deleted image row: %v", id)
	}
}

func TestRejectsPathOutsideSource(t *testing.T) {
	src := t.TempDir()
	outside := t.TempDir()
	img := filepath.Join(src, "a.png")
	secret := filepath.Join(outside, "secret.png")
	writePNG(t, img, color.NRGBA{R: 9, G: 9, B: 9, A: 255}, "")
	writePNG(t, secret, color.NRGBA{R: 3, G: 1, B: 4, A: 255}, "SECRET_MARKER_DO_NOT_LEAK")
	before := snapshot(t, outside)

	app, err := bench.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	ts := httptest.NewServer(New(app, fstest.MapFS{}).Handler())
	t.Cleanup(ts.Close)
	proj := t.TempDir()
	pid := createProject(t, ts.URL, "回看", proj)
	postOK(t, ts.URL+"/api/sources", fmt.Sprintf(`{"path":%s,"project_id":%d}`, jsonString(src), pid))
	app.ScanNow(context.Background())
	list := getJSON(t, ts.URL+"/api/images?status=unreviewed")
	id := int(list["items"].([]any)[0].(map[string]any)["id"].(float64))
	if err := app.DB.SetImagePath(int64(id), secret); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(fmt.Sprintf("%s/api/raw/%d", ts.URL, id))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d body %s", res.StatusCode, body)
	}
	if bytes.Contains(body, []byte("SECRET_MARKER_DO_NOT_LEAK")) {
		t.Fatal("leaked outside file")
	}
	if got := snapshot(t, outside); !sameSnap(before, got) {
		t.Fatal("outside file changed")
	}
}

func TestRawAndUI(t *testing.T) {
	ts, _ := startApp(t)
	res, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Contains(body, []byte("ok")) {
		t.Fatalf("index %d %s", res.StatusCode, body)
	}
	res, err = http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("health %d", res.StatusCode)
	}
}

func startApp(t *testing.T) (*httptest.Server, *bench.App) {
	t.Helper()
	app, err := bench.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app.Start()
	assets := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>ok</title>")}}
	ts := httptest.NewServer(New(app, assets).Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = app.Close()
	})
	return ts, app
}

func postOK(t *testing.T, url, body string) {
	t.Helper()
	res := postJSON(t, url, body)
	if res["error"] != nil {
		t.Fatalf("POST %s: %v", url, res)
	}
}

func postJSON(t *testing.T, url, body string) map[string]any {
	t.Helper()
	res, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	b, _ := io.ReadAll(res.Body)
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("POST %s status %d body %s", url, res.StatusCode, b)
	}
	if res.StatusCode >= 300 {
		t.Fatalf("POST %s status %d body %s", url, res.StatusCode, b)
	}
	return out
}

func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("GET %s: %s", url, b)
	}
	if res.StatusCode >= 300 {
		t.Fatalf("GET %s status %d body %s", url, res.StatusCode, b)
	}
	return out
}

func createProject(t *testing.T, base, name, dir string) int64 {
	t.Helper()
	res := postJSON(t, base+"/api/projects", fmt.Sprintf(`{"name":%s,"dir":%s}`, jsonString(name), jsonString(dir)))
	id, ok := res["id"].(float64)
	if !ok || id <= 0 {
		t.Fatalf("create project: %#v", res)
	}
	return int64(id)
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(mustRead(t, path))
		out[rel] = fmt.Sprintf("%x %d %d %v", sum, info.Size(), info.ModTime().UnixNano(), info.Mode())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameSnap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writePNG(t *testing.T, path string, c color.NRGBA, prompt string) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 20, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 20; x++ {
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
	f.Close()
	if prompt != "" {
		if err := insertPrompt(path, prompt); err != nil {
			t.Fatal(err)
		}
	}
}

func insertPrompt(path, val string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	data := append(append([]byte("prompt"), 0), []byte(val)...)
	payload := append([]byte("tEXt"), data...)
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.Write(payload)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(payload))
	i := bytes.Index(b, []byte{0, 0, 0, 0, 'I', 'E', 'N', 'D'})
	if i < 0 {
		return os.ErrNotExist
	}
	out := append(append(append([]byte{}, b[:i]...), buf.Bytes()...), b[i:]...)
	return os.WriteFile(path, out, 0o644)
}
