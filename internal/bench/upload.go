package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
)

func uploadFile(ctx context.Context, httpClient, s3Client *http.Client, cfg HostConfig, path, filename string) (string, error) {
	switch cfg.Mode {
	case "http":
		return uploadHTTP(ctx, httpClient, cfg, path, filename)
	case "s3":
		return uploadS3(ctx, s3Client, cfg.S3, path, filename)
	default:
		return "", ue(400, "还没有配置图床。到设置里填上传地址后再分享。")
	}
}

func uploadHTTP(ctx context.Context, client *http.Client, cfg HostConfig, path, filename string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	filename = safeFilename(filename)
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	errCh := make(chan error, 1)
	go func() {
		err := writeMultipart(mw, cfg.HTTP, filename, filepath.Ext(filename), f)
		if cerr := mw.Close(); err == nil {
			err = cerr
		}
		_ = pw.CloseWithError(err)
		errCh <- err
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.HTTP.UploadURL, pr)
	if err != nil {
		_ = pr.Close()
		<-errCh
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "gacha-bench/"+Version)
	for _, kv := range cfg.HTTP.Headers {
		req.Header.Set(kv.Key, kv.Value)
	}
	resp, doErr := client.Do(req)
	_ = pr.Close()
	writeErr := <-errCh
	if doErr != nil {
		return "", fmt.Errorf("连接图床失败：%v", doErr)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if writeErr != nil {
		return "", writeErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("图床返回 %d。%s", resp.StatusCode, responseHint(body))
	}
	url, err := ExtractURL(body, cfg.HTTP.URLPath)
	if err != nil {
		return "", err
	}
	return url, nil
}

func writeMultipart(mw *multipart.Writer, cfg HTTPConfig, filename, ext string, r io.Reader) error {
	for _, kv := range cfg.Fields {
		if err := mw.WriteField(kv.Key, kv.Value); err != nil {
			return err
		}
	}
	h := make(textproto.MIMEHeader)
	field := cfg.FileField
	if field == "" {
		field = "file"
	}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, escapeQuotes(field), escapeQuotes(filename)))
	h.Set("Content-Type", ContentTypeFor(ext))
	part, err := mw.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, r)
	return err
}

func escapeQuotes(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

func safeFilename(name string) string {
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '\\' || r == '/' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "image"
	}
	return name
}

// ExtractURL finds an http(s) URL in a figure-host response.
func ExtractURL(body []byte, dotted string) (string, error) {
	body = bytes.TrimSpace(bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF}))
	if len(body) == 0 {
		return "", fmt.Errorf("图床没有返回内容")
	}
	dotted = strings.TrimSpace(dotted)
	if !bytes.HasPrefix(body, []byte("{")) && !bytes.HasPrefix(body, []byte("[")) && !bytes.HasPrefix(body, []byte(`"`)) {
		s := strings.TrimSpace(string(body))
		if dotted == "" && looksLikeURL(s) {
			return s, nil
		}
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		s := strings.TrimSpace(string(body))
		if dotted == "" && looksLikeURL(s) {
			return s, nil
		}
		return "", fmt.Errorf("图床返回的不是链接：%s", snippet(body))
	}
	if s, ok := v.(string); ok && dotted == "" && looksLikeURL(s) {
		return strings.TrimSpace(s), nil
	}
	if dotted != "" {
		found, ok := walkPath(v, dotted)
		if !ok {
			return "", fmt.Errorf("返回里没有字段 %s。%s", dotted, responseHint(body))
		}
		s, ok := found.(string)
		if !ok || !looksLikeURL(s) {
			return "", fmt.Errorf("字段 %s 不是链接。%s", dotted, responseHint(body))
		}
		return strings.TrimSpace(s), nil
	}
	for _, p := range []string{
		"url", "link", "data.url", "data.link", "data.links.url",
		"data.image.url", "image.url", "image.display_url", "data.display_url", "data.link.url",
	} {
		if found, ok := walkPath(v, p); ok {
			if s, ok := found.(string); ok && looksLikeURL(s) {
				return strings.TrimSpace(s), nil
			}
		}
	}
	return "", fmt.Errorf("没有在返回里找到图片链接。%s", responseHint(body))
}

func walkPath(v any, dotted string) (any, bool) {
	cur := v
	for _, p := range strings.Split(dotted, ".") {
		if p == "" {
			return nil, false
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[p]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func looksLikeURL(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

func responseHint(body []byte) string {
	var v any
	if json.Unmarshal(body, &v) == nil {
		for _, k := range []string{"message", "error", "msg", "data.message", "data.error"} {
			if found, ok := walkPath(v, k); ok {
				if s, ok := found.(string); ok && strings.TrimSpace(s) != "" {
					return "图床说：" + limitRunes(s, 180)
				}
			}
		}
	}
	return "返回片段：" + snippet(body)
}

func snippet(body []byte) string {
	s := strings.Join(strings.Fields(string(body)), " ")
	return limitRunes(s, 180)
}

func limitRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
