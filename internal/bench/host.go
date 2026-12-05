package bench

import (
	"encoding/json"
	"net/url"
	"strings"
	"unicode"
)

type KV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Set   bool   `json:"set,omitempty"`
}

type HTTPConfig struct {
	UploadURL string `json:"upload_url"`
	FileField string `json:"file_field"`
	URLPath   string `json:"url_path"`
	Headers   []KV   `json:"headers"`
	Fields    []KV   `json:"fields"`
}

type S3Config struct {
	Endpoint     string `json:"endpoint"`
	Region       string `json:"region"`
	Bucket       string `json:"bucket"`
	AccessKey    string `json:"access_key"`
	SecretKey    string `json:"secret_key"`
	AccessKeySet bool   `json:"access_key_set,omitempty"`
	SecretKeySet bool   `json:"secret_key_set,omitempty"`
	Prefix       string `json:"prefix"`
	PublicBase   string `json:"public_base"`
	PathStyle    bool   `json:"path_style"`
	ACL          string `json:"acl"`
}

type HostConfig struct {
	Mode string     `json:"mode"`
	Name string     `json:"name"`
	HTTP HTTPConfig `json:"http"`
	S3   S3Config   `json:"s3"`
}

type SettingsView struct {
	Version string     `json:"version"`
	DataDir string     `json:"data_dir"`
	Host    HostConfig `json:"host"`
}

func emptyHost() HostConfig {
	return HostConfig{
		HTTP: HTTPConfig{FileField: "file", Headers: []KV{}, Fields: []KV{}},
		S3:   S3Config{Region: "us-east-1", PathStyle: true},
	}
}

func (c *HostConfig) normalize() {
	c.Mode = strings.TrimSpace(c.Mode)
	c.Name = strings.TrimSpace(c.Name)
	c.HTTP.UploadURL = strings.TrimSpace(c.HTTP.UploadURL)
	c.HTTP.FileField = safeFieldName(c.HTTP.FileField)
	c.HTTP.URLPath = strings.TrimSpace(c.HTTP.URLPath)
	c.HTTP.Headers = cleanHeaders(c.HTTP.Headers)
	c.HTTP.Fields = cleanFields(c.HTTP.Fields)
	c.S3.Endpoint = strings.TrimSpace(c.S3.Endpoint)
	c.S3.Region = strings.TrimSpace(c.S3.Region)
	if c.S3.Region == "" {
		c.S3.Region = "us-east-1"
	}
	c.S3.Bucket = strings.TrimSpace(c.S3.Bucket)
	c.S3.AccessKey = strings.TrimSpace(c.S3.AccessKey)
	c.S3.SecretKey = strings.TrimSpace(c.S3.SecretKey)
	c.S3.Prefix = strings.Trim(strings.TrimSpace(c.S3.Prefix), "/")
	c.S3.PublicBase = strings.TrimSpace(c.S3.PublicBase)
	c.S3.ACL = strings.TrimSpace(c.S3.ACL)
	if strings.Contains(c.S3.Prefix, "..") {
		c.S3.Prefix = strings.ReplaceAll(c.S3.Prefix, "..", "")
	}
}

func (c HostConfig) displayName() string {
	if strings.TrimSpace(c.Name) != "" {
		return strings.TrimSpace(c.Name)
	}
	switch c.Mode {
	case "s3":
		return "S3"
	case "http":
		return "HTTP"
	default:
		return ""
	}
}

func (c HostConfig) ready() error {
	switch c.Mode {
	case "http":
		if c.HTTP.UploadURL == "" {
			return ue(400, "还没有配置图床。到设置里填上传地址后再分享。")
		}
		if strings.Contains(c.HTTP.UploadURL, "你的") {
			return ue(400, "上传地址里还留着占位文字，换成你自己的地址后再分享。")
		}
		return checkHTTPURL(c.HTTP.UploadURL)
	case "s3":
		if c.S3.Endpoint == "" || c.S3.Bucket == "" || c.S3.AccessKey == "" || c.S3.SecretKey == "" {
			return ue(400, "S3 图床还缺地址、桶或密钥。")
		}
		if err := checkHTTPURL(c.S3.Endpoint); err != nil {
			return err
		}
		if c.S3.PublicBase != "" {
			return checkHTTPURL(c.S3.PublicBase)
		}
		return nil
	default:
		return ue(400, "还没有配置图床。到设置里填上传地址后再分享。")
	}
}

func checkHTTPURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ue(400, "地址需要是 http 或 https。")
	}
	return nil
}

func (a *App) loadHost() (HostConfig, error) {
	cfg := emptyHost()
	raw, ok, err := a.DB.GetSetting("host")
	if err != nil {
		return HostConfig{}, err
	}
	if ok {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			cfg = emptyHost()
		}
	}
	cfg.normalize()
	return cfg, nil
}

func (a *App) Settings() (SettingsView, error) {
	cfg, err := a.loadHost()
	if err != nil {
		return SettingsView{}, err
	}
	return SettingsView{Version: Version, DataDir: a.DataDir, Host: redactHost(cfg)}, nil
}

func redactHost(c HostConfig) HostConfig {
	c.S3.AccessKeySet = strings.TrimSpace(c.S3.AccessKey) != ""
	c.S3.SecretKeySet = strings.TrimSpace(c.S3.SecretKey) != ""
	c.S3.AccessKey = ""
	c.S3.SecretKey = ""
	c.HTTP.Headers = redactKV(c.HTTP.Headers)
	c.HTTP.Fields = redactKV(c.HTTP.Fields)
	return c
}

func redactKV(in []KV) []KV {
	if len(in) == 0 {
		return []KV{}
	}
	out := make([]KV, len(in))
	for i, kv := range in {
		out[i] = KV{Key: kv.Key, Set: strings.TrimSpace(kv.Value) != ""}
	}
	return out
}

func mergeHost(prev, next HostConfig) HostConfig {
	if strings.TrimSpace(next.S3.AccessKey) == "" {
		next.S3.AccessKey = prev.S3.AccessKey
	}
	if strings.TrimSpace(next.S3.SecretKey) == "" {
		next.S3.SecretKey = prev.S3.SecretKey
	}
	next.HTTP.Headers = mergeKV(prev.HTTP.Headers, next.HTTP.Headers)
	next.HTTP.Fields = mergeKV(prev.HTTP.Fields, next.HTTP.Fields)
	next.S3.AccessKeySet = false
	next.S3.SecretKeySet = false
	return next
}

func mergeKV(prev, next []KV) []KV {
	old := map[string]string{}
	for _, kv := range prev {
		if _, ok := old[kv.Key]; !ok {
			old[kv.Key] = kv.Value
		}
	}
	for i := range next {
		next[i].Set = false
		if strings.TrimSpace(next[i].Value) == "" {
			if v, ok := old[next[i].Key]; ok {
				next[i].Value = v
			}
		}
	}
	return next
}

func (a *App) SaveHost(c HostConfig) error {
	switch strings.TrimSpace(c.Mode) {
	case "", "http", "s3":
	default:
		return ue(400, "不认识的图床类型。")
	}
	prev, err := a.loadHost()
	if err != nil {
		return err
	}
	c.normalize()
	c = mergeHost(prev, c)
	c.normalize()
	if c.HTTP.UploadURL != "" {
		if err := checkHTTPURL(c.HTTP.UploadURL); err != nil {
			return err
		}
	}
	if c.S3.Endpoint != "" {
		if err := checkHTTPURL(c.S3.Endpoint); err != nil {
			return err
		}
	}
	if c.S3.PublicBase != "" {
		if err := checkHTTPURL(c.S3.PublicBase); err != nil {
			return err
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return a.DB.SetSetting("host", string(b))
}

func (a *App) hostConfig() (HostConfig, error) {
	return a.loadHost()
}

func safeFieldName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "file"
	}
	for _, r := range s {
		if r != '-' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return "file"
		}
	}
	return s
}

func cleanHeaders(in []KV) []KV {
	if len(in) > 20 {
		in = in[:20]
	}
	out := []KV{}
	for _, kv := range in {
		k := strings.TrimSpace(kv.Key)
		if !validHeaderName(k) || blockedHeader(k) {
			continue
		}
		out = append(out, KV{Key: k, Value: sanitizeHeaderValue(kv.Value)})
	}
	return out
}

func cleanFields(in []KV) []KV {
	if len(in) > 20 {
		in = in[:20]
	}
	out := []KV{}
	for _, kv := range in {
		k := safeFieldName(kv.Key)
		if strings.TrimSpace(kv.Key) == "" || k == "file" && strings.TrimSpace(kv.Key) != "file" {
			if strings.TrimSpace(kv.Key) == "" {
				continue
			}
		}
		if strings.TrimSpace(kv.Key) == "" {
			continue
		}
		if !validFieldKey(kv.Key) {
			continue
		}
		out = append(out, KV{Key: strings.TrimSpace(kv.Key), Value: sanitizeHeaderValue(kv.Value)})
	}
	return out
}

func validFieldKey(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != '-' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func validHeaderName(s string) bool {
	if s == "" || len(s) > 80 {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r >= 127 || r == ':' {
			return false
		}
	}
	return true
}

func blockedHeader(k string) bool {
	switch strings.ToLower(k) {
	case "host", "content-length", "content-type", "transfer-encoding", "connection", "keep-alive", "upgrade", "te", "trailer":
		return true
	default:
		return false
	}
}

func sanitizeHeaderValue(v string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, v)
}
