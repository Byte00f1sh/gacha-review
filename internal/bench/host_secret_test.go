package bench

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSettingsHideSecretsAndBlankKeepsThem(t *testing.T) {
	app, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	err = app.SaveHost(HostConfig{
		Mode: "s3",
		S3: S3Config{
			Endpoint:  "https://s3.example",
			Region:    "us-east-1",
			Bucket:    "rolls",
			AccessKey: "AKIAEXAMPLE",
			SecretKey: "SECRET-VALUE",
			PathStyle: true,
		},
		HTTP: HTTPConfig{
			Headers: []KV{{Key: "Authorization", Value: "Bearer hide-me"}},
			Fields:  []KV{{Key: "key", Value: "field-secret"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := app.Settings()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view)
	for _, secret := range []string{"SECRET-VALUE", "hide-me", "field-secret", "AKIAEXAMPLE"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("settings leaked %s: %s", secret, raw)
		}
	}
	if !view.Host.S3.SecretKeySet || !view.Host.S3.AccessKeySet || view.Host.S3.SecretKey != "" || view.Host.S3.AccessKey != "" {
		t.Fatalf("s3 flags %#v", view.Host.S3)
	}
	if len(view.Host.HTTP.Headers) != 1 || !view.Host.HTTP.Headers[0].Set || view.Host.HTTP.Headers[0].Value != "" {
		t.Fatalf("headers %#v", view.Host.HTTP.Headers)
	}
	blank := view.Host
	blank.Mode = "s3"
	blank.S3.Endpoint = "https://s3.example"
	blank.S3.Region = "us-east-1"
	blank.S3.Bucket = "rolls"
	blank.S3.PathStyle = true
	if err := app.SaveHost(blank); err != nil {
		t.Fatal(err)
	}
	full, err := app.hostConfig()
	if err != nil {
		t.Fatal(err)
	}
	if full.S3.SecretKey != "SECRET-VALUE" || full.S3.AccessKey != "AKIAEXAMPLE" {
		t.Fatalf("blank save cleared keys: %#v", full.S3)
	}
	if len(full.HTTP.Headers) != 1 || !strings.Contains(full.HTTP.Headers[0].Value, "hide-me") {
		t.Fatalf("blank header %#v", full.HTTP.Headers)
	}
	if len(full.HTTP.Fields) != 1 || full.HTTP.Fields[0].Value != "field-secret" {
		t.Fatalf("blank field %#v", full.HTTP.Fields)
	}
}
