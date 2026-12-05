package bench

import "testing"

func TestExtractURL(t *testing.T) {
	cases := []struct {
		body string
		path string
		want string
	}{
		{`{"data":{"url":"https://cdn.example/a.png"}}`, "data.url", "https://cdn.example/a.png"},
		{`{"data":{"links":{"url":"https://lsky.example/x.jpg"}}}`, "", "https://lsky.example/x.jpg"},
		{`{"image":{"url":"https://chevereto.example/i.png"}}`, "image.url", "https://chevereto.example/i.png"},
		{"https://plain.example/a.webp\n", "", "https://plain.example/a.webp"},
		{`"https://quoted.example/a.png"`, "", "https://quoted.example/a.png"},
	}
	for _, tc := range cases {
		got, err := ExtractURL([]byte(tc.body), tc.path)
		if err != nil {
			t.Fatalf("body %s: %v", tc.body, err)
		}
		if got != tc.want {
			t.Fatalf("got %s want %s", got, tc.want)
		}
	}
	if _, err := ExtractURL([]byte(`{"success":false,"message":"token invalid"}`), "data.url"); err == nil {
		t.Fatal("expected error")
	}
}
