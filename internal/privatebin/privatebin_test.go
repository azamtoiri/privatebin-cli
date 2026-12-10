package privatebin

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"privatebin-cli/internal/base58"
)

func decrypt(t *testing.T, adata json.RawMessage, ctB64 string, pasteKey []byte, password string) string {
	t.Helper()
	var params []json.RawMessage
	if err := json.Unmarshal(adata, &params); err != nil {
		t.Fatal(err)
	}
	var cp []any
	if err := json.Unmarshal(params[0], &cp); err != nil {
		t.Fatal(err)
	}
	iv, _ := base64.StdEncoding.DecodeString(cp[0].(string))
	salt, _ := base64.StdEncoding.DecodeString(cp[1].(string))
	ct, _ := base64.StdEncoding.DecodeString(ctB64)
	key, err := deriveKey(pasteKey, password, salt)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := newGCM(key)
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := gcm.Open(nil, iv, ct, adata)
	if err != nil {
		t.Fatalf("gcm open: %v", err)
	}
	plain, err := io.ReadAll(flate.NewReader(bytes.NewReader(compressed)))
	if err != nil {
		t.Fatal(err)
	}
	var pd pasteData
	if err := json.Unmarshal(plain, &pd); err != nil {
		t.Fatal(err)
	}
	return pd.Paste
}

func TestParseExpire(t *testing.T) {
	cases := map[string]Expire{"5m": "5min", "10min": "10min", "1h": "1hour", "1d": "1day",
		"1w": "1week", "1M": "1month", "1month": "1month", "1y": "1year", "never": "never"}
	for in, want := range cases {
		got, err := ParseExpire(in)
		if err != nil || got != want {
			t.Errorf("ParseExpire(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "1m", "2h", "forever"} {
		if _, err := ParseExpire(bad); err == nil {
			t.Errorf("ParseExpire(%q): expected error", bad)
		}
	}
}

func TestParseFormatter(t *testing.T) {
	cases := []struct {
		in, file string
		want     Formatter
	}{
		{"txt", "", FormatPlaintext},
		{"plain", "x.go", FormatPlaintext},
		{"src", "", FormatCode},
		{"markdown", "", FormatMarkdown},
		{"auto", "", FormatPlaintext},
		{"auto", "README.md", FormatMarkdown},
		{"auto", "dir/main.GO", FormatCode},
		{"auto", "Makefile", FormatCode},
		{"auto", "notes.txt", FormatPlaintext},
	}
	for _, c := range cases {
		got, err := ParseFormatter(c.in, c.file)
		if err != nil || got != c.want {
			t.Errorf("ParseFormatter(%q, %q) = %q, %v; want %q", c.in, c.file, got, err, c.want)
		}
	}
	if _, err := ParseFormatter("html", ""); err == nil {
		t.Error("expected error for unknown format")
	}
}

func TestAdataSerialization(t *testing.T) {
	iv := bytes.Repeat([]byte{1}, ivSize)
	salt := bytes.Repeat([]byte{2}, saltSize)
	got, err := buildAdata(iv, salt, FormatCode, true)
	if err != nil {
		t.Fatal(err)
	}
	want := `[["AQEBAQEBAQEBAQEBAQEBAQ==","AgICAgICAgI=",100000,256,128,"aes","gcm","zlib"],"syntaxhighlighting",0,1]`
	if string(got) != want {
		t.Errorf("adata =\n%s\nwant\n%s", got, want)
	}
}

func TestEncryptRoundTrip(t *testing.T) {
	for _, pw := range []string{"", "s3cret ü"} {
		content := "hello, мир\n"
		enc, err := encrypt(content, pw, FormatPlaintext, false, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if got := decrypt(t, enc.adata, enc.ct, enc.pasteKey, pw); got != content {
			t.Errorf("round trip = %q, want %q", got, content)
		}
	}
}

func TestWrongPasswordFails(t *testing.T) {
	enc, err := encrypt("x", "right", FormatPlaintext, false, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := deriveKey(enc.pasteKey, "wrong", make([]byte, saltSize))
	gcm, _ := newGCM(key)
	ct, _ := base64.StdEncoding.DecodeString(enc.ct)
	if _, err := gcm.Open(nil, make([]byte, ivSize), ct, enc.adata); err == nil {
		t.Fatal("expected authentication failure")
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	ok := map[string]string{
		"https://privatebin.net":    "https://privatebin.net/",
		"https://privatebin.net/":   "https://privatebin.net/",
		"https://x.org/pb/?foo#bar": "https://x.org/pb/",
		"http://localhost:8080":     "http://localhost:8080/",
		"http://127.0.0.1:8080/":    "http://127.0.0.1:8080/",
	}
	for in, want := range ok {
		got, err := NormalizeBaseURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeBaseURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"http://privatebin.net/", "ftp://x/", "privatebin.net", ""} {
		if _, err := NormalizeBaseURL(bad); err == nil {
			t.Errorf("NormalizeBaseURL(%q): expected error", bad)
		}
	}
}

func TestClientCreate(t *testing.T) {
	var gotReq createRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if h := r.Header.Get("X-Requested-With"); h != "JSONHttpRequest" {
			t.Errorf("X-Requested-With = %q", h)
		}
		if h := r.Header.Get("Content-Type"); h != "application/json" {
			t.Errorf("Content-Type = %q", h)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = io.WriteString(w, `{"status":0,"id":"a1b2c3d4e5f6a7b8","url":"/?a1b2c3d4e5f6a7b8","deletetoken":"tok"}`)
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	res, err := c.Create(context.Background(), Paste{Content: "hi", Password: "pw", Expire: "1day", Formatter: FormatMarkdown, Burn: true})
	if err != nil {
		t.Fatal(err)
	}
	if gotReq.V != 2 || gotReq.Meta.Expire != "1day" {
		t.Errorf("request = %+v", gotReq)
	}
	if !strings.Contains(string(gotReq.Adata), `"markdown",0,1]`) {
		t.Errorf("adata = %s", gotReq.Adata)
	}
	prefix := srv.URL + "/?a1b2c3d4e5f6a7b8#-"
	if !strings.HasPrefix(res.URL, prefix) {
		t.Fatalf("url = %q, want prefix %q", res.URL, prefix)
	}
	key, ok := base58.Decode(strings.TrimPrefix(res.URL, prefix))
	if !ok {
		t.Fatal("fragment is not base58")
	}
	if got := decrypt(t, gotReq.Adata, gotReq.CT, key, "pw"); got != "hi" {
		t.Errorf("server-side decrypt = %q", got)
	}
	if want := srv.URL + "/?pasteid=a1b2c3d4e5f6a7b8&deletetoken=tok"; res.DeleteURL != want {
		t.Errorf("delete url = %q, want %q", res.DeleteURL, want)
	}
}

func TestClientErrors(t *testing.T) {
	cases := []struct {
		name    string
		code    int
		body    string
		wantAPI bool
	}{
		{"api error", 200, `{"status":1,"message":"Please wait 10 seconds between each post."}`, true},
		{"html", 502, `<html>bad gateway</html>`, false},
		{"http error json ok", 500, `{"status":0,"id":"x","deletetoken":"y"}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.code)
				_, _ = io.WriteString(w, c.body)
			}))
			defer srv.Close()
			_, err := (&Client{BaseURL: srv.URL, HTTP: srv.Client()}).Create(context.Background(), Paste{Content: "x", Expire: "1week", Formatter: FormatPlaintext})
			var apiErr *APIError
			var netErr *NetworkError
			if c.wantAPI {
				if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Message, "10 seconds") {
					t.Errorf("err = %v, want APIError", err)
				}
			} else if !errors.As(err, &netErr) {
				t.Errorf("err = %v, want NetworkError", err)
			}
		})
	}
}
