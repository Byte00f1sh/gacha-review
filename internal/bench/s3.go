package bench

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

func uploadS3(ctx context.Context, client *http.Client, cfg S3Config, filePath, filename string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	sum, err := hashFile(f)
	if err != nil {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	key := objectKey(cfg.Prefix, filename)
	put, err := s3URL(cfg.Endpoint, cfg.Bucket, key, cfg.PathStyle)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, put, f)
	if err != nil {
		return "", err
	}
	req.ContentLength = fi.Size()
	req.Host = req.URL.Host
	req.Header.Set("Content-Type", ContentTypeFor(pathExt(filename)))
	if cfg.ACL != "" {
		req.Header.Set("x-amz-acl", cfg.ACL)
	}
	signAWS4(req, sum, cfg.AccessKey, cfg.SecretKey, cfg.Region, "s3", time.Now())
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接对象存储失败：%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("对象存储返回 %d。%s", resp.StatusCode, snippet(body))
	}
	if base := strings.TrimSpace(cfg.PublicBase); base != "" {
		return joinPublic(base, key), nil
	}
	return put, nil
}

func hashFile(f io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func objectKey(prefix, filename string) string {
	filename = safeFilename(filename)
	var b [4]byte
	_, _ = rand.Read(b[:])
	tail := time.Now().UTC().Format("2006/01/02/150405") + "-" + hex.EncodeToString(b[:]) + "-" + filename
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return tail
	}
	return prefix + "/" + tail
}

func pathExt(name string) string {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return ""
	}
	return name[i:]
}

func s3URL(endpoint, bucket, key string, pathStyle bool) (string, error) {
	eu, err := url.Parse(endpoint)
	if err != nil || eu.Host == "" || (eu.Scheme != "http" && eu.Scheme != "https") {
		return "", fmt.Errorf("对象存储地址不对")
	}
	key = strings.TrimLeft(key, "/")
	u := *eu
	if pathStyle {
		u.Path = path.Join("/", eu.Path, bucket, key)
		u.RawPath = ""
	} else {
		u.Host = bucket + "." + eu.Host
		u.Path = path.Join("/", key)
		u.RawPath = ""
	}
	return u.String(), nil
}

func joinPublic(base, key string) string {
	base = strings.TrimRight(base, "/")
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return base + "/" + strings.Join(parts, "/")
}

func signAWS4(req *http.Request, payloadHash, access, secret, region, service string, now time.Time) {
	amz := now.UTC().Format("20060102T150405Z")
	date := amz[:8]
	req.Header.Set("x-amz-date", amz)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	if req.Host == "" {
		req.Host = req.URL.Host
	}
	names := signedHeaderNames(req)
	canonHeaders := ""
	for _, name := range names {
		canonHeaders += name + ":" + canonHeaderValue(headerValue(req, name)) + "\n"
	}
	signed := strings.Join(names, ";")
	canonURI := req.URL.EscapedPath()
	if canonURI == "" {
		canonURI = "/"
	}
	canonical := strings.Join([]string{
		req.Method,
		canonURI,
		canonicalQuery(req.URL.Query()),
		canonHeaders,
		signed,
		payloadHash,
	}, "\n")
	scope := date + "/" + region + "/" + service + "/aws4_request"
	sts := "AWS4-HMAC-SHA256\n" + amz + "\n" + scope + "\n" + hexSHA256(canonical)
	key := deriveSigningKey(secret, date, region, service)
	sig := hex.EncodeToString(hmacSHA256(key, sts))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", access, scope, signed, sig))
}

func signedHeaderNames(req *http.Request) []string {
	set := map[string]struct{}{"host": {}}
	if req.Header.Get("Content-Type") != "" {
		set["content-type"] = struct{}{}
	}
	if req.Header.Get("Range") != "" {
		set["range"] = struct{}{}
	}
	for k := range req.Header {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "x-amz-") {
			set[lk] = struct{}{}
		}
	}
	names := make([]string, 0, len(set))
	for k := range set {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

func headerValue(req *http.Request, name string) string {
	if name == "host" {
		return req.Host
	}
	return req.Header.Get(name)
}

func canonHeaderValue(v string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(v)), " ")
}

func canonicalQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	type pair struct{ k, v string }
	var pairs []pair
	for k, vs := range q {
		ek := url.QueryEscape(k)
		for _, v := range vs {
			pairs = append(pairs, pair{ek, url.QueryEscape(v)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k == pairs[j].k {
			return pairs[i].v < pairs[j].v
		}
		return pairs[i].k < pairs[j].k
	})
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(p.k)
		b.WriteByte('=')
		b.WriteString(p.v)
	}
	return b.String()
}

func deriveSigningKey(secret, date, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), date)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(data))
	return m.Sum(nil)
}

func hexSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
