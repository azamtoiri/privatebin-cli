package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeServer struct {
	*httptest.Server
	requests []map[string]any
}

func newFakeServer(t *testing.T, response string) *fakeServer {
	t.Helper()
	fs := &fakeServer{}
	fs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fs.requests = append(fs.requests, body)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(fs.Close)
	return fs
}

const okResponse = `{"status":0,"id":"a1b2c3d4e5f6a7b8","deletetoken":"tok"}`

type harness struct {
	env            *env
	stdout, stderr *bytes.Buffer
	envVars        map[string]string
	copied         string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, envVars: map[string]string{"XDG_CONFIG_HOME": t.TempDir()}}
	h.env = &env{
		stdin:          strings.NewReader(""),
		stdout:         h.stdout,
		stderr:         h.stderr,
		stdinIsTTY:     true,
		getenv:         func(k string) string { return h.envVars[k] },
		promptPassword: func() (string, error) { return "prompted", nil },
		copyToClip:     func(s string) error { h.copied = s; return nil },
	}
	return h
}

func (h *harness) run(args ...string) int { return execute(h.env, args) }

func adata(t *testing.T, req map[string]any) []any {
	t.Helper()
	a, ok := req["adata"].([]any)
	if !ok || len(a) != 4 {
		t.Fatalf("bad adata: %v", req["adata"])
	}
	return a
}

func TestDefaultOutput(t *testing.T) {
	srv := newFakeServer(t, okResponse)
	h := newHarness(t)
	code := h.run("--url", srv.URL, "--content", "hello")
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, h.stderr)
	}
	lines := strings.Split(strings.TrimRight(h.stdout.String(), "\n"), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], srv.URL+"/?a1b2c3d4e5f6a7b8#") {
		t.Errorf("stdout = %q", h.stdout)
	}
	if want := "Delete URL: " + srv.URL + "/?pasteid=a1b2c3d4e5f6a7b8&deletetoken=tok\n"; h.stderr.String() != want {
		t.Errorf("stderr = %q, want %q", h.stderr, want)
	}
	req := srv.requests[0]
	if req["meta"].(map[string]any)["expire"] != "1week" {
		t.Errorf("expire = %v", req["meta"])
	}
	a := adata(t, req)
	if a[1] != "plaintext" || a[2] != float64(0) || a[3] != float64(0) {
		t.Errorf("adata = %v", a)
	}
}

func TestJSONAndCopy(t *testing.T) {
	srv := newFakeServer(t, okResponse)
	h := newHarness(t)
	if code := h.run("--url", srv.URL, "--content", "x", "--json", "-c", "-d", "1h"); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	var out map[string]string
	if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil {
		t.Fatalf("stdout not JSON: %q", h.stdout)
	}
	for _, k := range []string{"url", "id", "deletetoken", "delete_url", "expire"} {
		if out[k] == "" {
			t.Errorf("missing %s in %v", k, out)
		}
	}
	if out["expire"] != "1hour" || h.copied != out["url"] {
		t.Errorf("out = %v, copied = %q", out, h.copied)
	}
	if h.stderr.Len() != 0 {
		t.Errorf("stderr should be empty with --json, got %q", h.stderr)
	}
}

func TestCopyFailureIsWarning(t *testing.T) {
	srv := newFakeServer(t, okResponse)
	h := newHarness(t)
	h.env.copyToClip = func(string) error { return errors.New("no tool") }
	if code := h.run("--url", srv.URL, "--content", "x", "--copy"); code != exitOK {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(h.stderr.String(), "warning: copy to clipboard failed") {
		t.Errorf("stderr = %q", h.stderr)
	}
}

func TestPrecedence(t *testing.T) {
	srv := newFakeServer(t, okResponse)
	h := newHarness(t)
	cfg := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(cfg, []byte("url: https://unused.example/\nduration: 1d\nformat: md\nburn: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.envVars["PBCLI_CONFIG"] = cfg
	h.envVars["PBCLI_URL"] = srv.URL
	h.envVars["PBCLI_FORMAT"] = "code"

	// env beats file (url, format); file beats default (duration, burn).
	if code := h.run("--content", "x"); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	a := adata(t, srv.requests[0])
	if a[1] != "syntaxhighlighting" || a[3] != float64(1) {
		t.Errorf("adata = %v", a)
	}
	if srv.requests[0]["meta"].(map[string]any)["expire"] != "1day" {
		t.Errorf("meta = %v", srv.requests[0]["meta"])
	}
	if !strings.Contains(h.stdout.String(), "#-") {
		t.Errorf("burn link should use #- variant: %q", h.stdout)
	}

	// flags beat everything, including --burn=false over config burn: true.
	h.stdout.Reset()
	if code := h.run("--content", "x", "-f", "txt", "-d", "never", "--burn=false"); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	a = adata(t, srv.requests[1])
	if a[1] != "plaintext" || a[3] != float64(0) || srv.requests[1]["meta"].(map[string]any)["expire"] != "never" {
		t.Errorf("request = %v", srv.requests[1])
	}
}

func TestFormatAutoFromFile(t *testing.T) {
	srv := newFakeServer(t, okResponse)
	h := newHarness(t)
	f := filepath.Join(t.TempDir(), "README.md")
	if err := os.WriteFile(f, []byte("# hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := h.run("--url", srv.URL, "-f", "auto", f); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	if a := adata(t, srv.requests[0]); a[1] != "markdown" {
		t.Errorf("formatter = %v", a[1])
	}
}

func TestPassword(t *testing.T) {
	srv := newFakeServer(t, okResponse)
	h := newHarness(t)
	h.envVars["PBCLI_PASSWORD"] = "fromenv"
	for _, args := range [][]string{
		{"--content", "x"},
		{"--content", "x", "-p", "flag"},
		{"--content", "x", "-P"},
	} {
		if code := h.run(append([]string{"--url", srv.URL}, args...)...); code != exitOK {
			t.Fatalf("%v: exit %d: %s", args, code, h.stderr)
		}
	}

	cases := map[string][]string{
		"both":         {"--content", "x", "-p", "a", "-P"},
		"empty flag":   {"--content", "x", "--password="},
		"empty prompt": {"--content", "x", "-P"},
	}
	h.env.promptPassword = func() (string, error) { return "", nil }
	for name, args := range cases {
		h.stderr.Reset()
		if code := h.run(append([]string{"--url", srv.URL}, args...)...); code != exitUsage {
			t.Errorf("%s: exit %d, want %d", name, code, exitUsage)
		}
	}
}

func TestExitCodes(t *testing.T) {
	apiSrv := newFakeServer(t, `{"status":1,"message":"Please wait 10 seconds between each post."}`)
	deadSrv := httptest.NewServer(http.NotFoundHandler())
	deadURL := deadSrv.URL
	deadSrv.Close()

	cases := []struct {
		name    string
		args    []string
		stdin   string
		tty     bool
		code    int
		wantErr string
	}{
		{"no input on tty", []string{"--url", apiSrv.URL}, "", true, exitUsage, "no input"},
		{"file and content", []string{"--content", "x", "file.txt"}, "", true, exitUsage, "mutually exclusive"},
		{"bad duration", []string{"--content", "x", "-d", "2h"}, "", true, exitUsage, "invalid duration"},
		{"bad format", []string{"--content", "x", "-f", "html"}, "", true, exitUsage, "invalid format"},
		{"http url", []string{"--content", "x", "-u", "http://example.com/"}, "", true, exitUsage, "https is required"},
		{"bad flag", []string{"--nope"}, "", true, exitUsage, "unknown flag"},
		{"empty stdin", []string{"--url", apiSrv.URL}, "  \n", false, exitUsage, "empty"},
		{"server error", []string{"--url", apiSrv.URL, "--content", "x"}, "", true, exitServer, "10 seconds"},
		{"network error", []string{"--url", deadURL, "--content", "x"}, "", true, exitNetwork, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.env.stdin = strings.NewReader(c.stdin)
			h.env.stdinIsTTY = c.tty
			if code := h.run(c.args...); code != c.code {
				t.Errorf("exit %d, want %d (stderr %q)", code, c.code, h.stderr)
			}
			if !strings.HasPrefix(h.stderr.String(), "pbcli: ") || !strings.Contains(h.stderr.String(), c.wantErr) {
				t.Errorf("stderr = %q, want pbcli: ...%s", h.stderr, c.wantErr)
			}
			if h.stdout.Len() != 0 {
				t.Errorf("stdout should be empty on error, got %q", h.stdout)
			}
		})
	}
}

func TestPipedStdin(t *testing.T) {
	srv := newFakeServer(t, okResponse)
	h := newHarness(t)
	h.env.stdin = strings.NewReader("piped\n")
	h.env.stdinIsTTY = false
	if code := h.run("--url", srv.URL); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
}
