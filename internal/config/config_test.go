package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultsWhenNoFile(t *testing.T) {
	s, err := Load("", envMap(map[string]string{"XDG_CONFIG_HOME": t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	if s != Defaults() {
		t.Errorf("got %+v, want defaults", s)
	}
}

func TestPrecedence(t *testing.T) {
	cfg := writeConfig(t, "url: https://file.example/\nduration: 1d\nformat: md\nburn: true\nsize_limit: 1MiB\ntimeout: 5s\n")
	env := map[string]string{EnvConfig: cfg, EnvDuration: "1h"}

	s, err := Load("", envMap(env))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{URL: "https://file.example/", Duration: "1h", Format: "md", Burn: true, SizeLimit: 1 << 20, Timeout: 5 * time.Second}
	if s != want {
		t.Errorf("got %+v, want %+v", s, want)
	}

	// --config beats PBCLI_CONFIG.
	other := writeConfig(t, "format: code\n")
	s, err = Load(other, envMap(env))
	if err != nil {
		t.Fatal(err)
	}
	if s.Format != "code" || s.URL != Defaults().URL {
		t.Errorf("got %+v", s)
	}
}

func TestXDGPath(t *testing.T) {
	xdg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(xdg, "pbcli"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "pbcli", "config.yaml"), []byte("duration: never\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load("", envMap(map[string]string{"XDG_CONFIG_HOME": xdg}))
	if err != nil || s.Duration != "never" {
		t.Errorf("got %+v, %v", s, err)
	}
}

func TestFileErrors(t *testing.T) {
	cases := map[string]string{
		"unknown key":   "password: x\n",
		"bad duration":  "duration: 2h\n",
		"bad format":    "format: html\n",
		"bad url":       "url: http://example.com/\n",
		"bad size":      "size_limit: lots\n",
		"bad timeout":   "timeout: soon\n",
		"bad burn type": "burn: maybe\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			p := writeConfig(t, body)
			_, err := Load(p, envMap(nil))
			if err == nil || !strings.Contains(err.Error(), p) {
				t.Errorf("err = %v, want error naming %s", err, p)
			}
		})
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml"), envMap(nil)); err == nil {
		t.Error("explicit missing config: expected error")
	}
}

func TestEmptyFile(t *testing.T) {
	s, err := Load(writeConfig(t, ""), envMap(nil))
	if err != nil || s != Defaults() {
		t.Errorf("got %+v, %v", s, err)
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{"10MiB": 10 << 20, "512KB": 512000, "1048576": 1 << 20, "2 M": 2 << 20, "100B": 100}
	for in, want := range cases {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "MiB", "-1", "0", "1.5MiB"} {
		if _, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q): expected error", bad)
		}
	}
}
