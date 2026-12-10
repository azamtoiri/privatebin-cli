// Package config resolves settings from the config file, env vars and
// built-in defaults. Flags are applied on top by the caller.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"privatebin-cli/internal/privatebin"
)

// Settings are the effective (pre-flag) settings.
type Settings struct {
	URL       string
	Duration  string
	Format    string
	Burn      bool
	SizeLimit int64
	Timeout   time.Duration
	// Proxy is the raw proxy URL; "" means not set (use HTTPS_PROXY & co).
	Proxy string
}

// Defaults returns the built-in defaults.
func Defaults() Settings {
	return Settings{
		URL:       "https://privatebin.net/",
		Duration:  "1w",
		Format:    "txt",
		Burn:      false,
		SizeLimit: 10 << 20,
		Timeout:   30 * time.Second,
	}
}

// Env var names.
const (
	EnvURL      = "PBCLI_URL"
	EnvDuration = "PBCLI_DURATION"
	EnvFormat   = "PBCLI_FORMAT"
	EnvPassword = "PBCLI_PASSWORD"
	EnvConfig   = "PBCLI_CONFIG"
	EnvProxy    = "PBCLI_PROXY"
)

type fileConfig struct {
	URL       *string `yaml:"url"`
	Duration  *string `yaml:"duration"`
	Format    *string `yaml:"format"`
	Burn      *bool   `yaml:"burn"`
	SizeLimit *string `yaml:"size_limit"`
	Timeout   *string `yaml:"timeout"`
	Proxy     *string `yaml:"proxy"`
}

// Load returns defaults overlaid by the config file and then env vars.
// flagPath is the --config value ("" if not given); getenv is usually os.Getenv.
func Load(flagPath string, getenv func(string) string) (Settings, error) {
	s := Defaults()

	path, explicit := flagPath, flagPath != ""
	if !explicit {
		if p := getenv(EnvConfig); p != "" {
			path, explicit = p, true
		}
	}
	if !explicit {
		path = defaultPath(getenv)
	}
	if path != "" {
		if err := applyFile(&s, path, explicit); err != nil {
			return s, err
		}
	}

	if v := getenv(EnvURL); v != "" {
		s.URL = v
	}
	if v := getenv(EnvDuration); v != "" {
		s.Duration = v
	}
	if v := getenv(EnvFormat); v != "" {
		s.Format = v
	}
	if v := getenv(EnvProxy); v != "" {
		s.Proxy = v
	}
	return s, nil
}

// defaultPath is $XDG_CONFIG_HOME/pbcli/config.yaml or ~/.config/pbcli/config.yaml
// on every OS; os.UserConfigDir is avoided to keep the path predictable.
func defaultPath(getenv func(string) string) string {
	if x := getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "pbcli", "config.yaml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "pbcli", "config.yaml")
}

func applyFile(s *Settings, path string, explicit bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		// A missing default config is fine; a missing explicitly requested one is not.
		if errors.Is(err, fs.ErrNotExist) && !explicit {
			return nil
		}
		return fmt.Errorf("config %s: %w", path, err)
	}

	var fc fileConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&fc); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("config %s: %w", path, err)
	}

	bad := func(key string, err error) error {
		return fmt.Errorf("config %s: key %q: %w", path, key, err)
	}
	if fc.URL != nil {
		if _, err := privatebin.NormalizeBaseURL(*fc.URL); err != nil {
			return bad("url", err)
		}
		s.URL = *fc.URL
	}
	if fc.Duration != nil {
		if _, err := privatebin.ParseExpire(*fc.Duration); err != nil {
			return bad("duration", err)
		}
		s.Duration = *fc.Duration
	}
	if fc.Format != nil {
		if err := privatebin.ValidateFormat(*fc.Format); err != nil {
			return bad("format", err)
		}
		s.Format = *fc.Format
	}
	if fc.Burn != nil {
		s.Burn = *fc.Burn
	}
	if fc.SizeLimit != nil {
		n, err := ParseSize(*fc.SizeLimit)
		if err != nil {
			return bad("size_limit", err)
		}
		s.SizeLimit = n
	}
	if fc.Timeout != nil {
		d, err := time.ParseDuration(*fc.Timeout)
		if err != nil {
			return bad("timeout", err)
		}
		if d <= 0 {
			return bad("timeout", errors.New("must be positive"))
		}
		s.Timeout = d
	}
	if fc.Proxy != nil && *fc.Proxy != "" {
		if _, err := ParseProxy(*fc.Proxy); err != nil {
			return bad("proxy", err)
		}
		s.Proxy = *fc.Proxy
	}
	return nil
}

// ParseProxy validates a proxy URL of the form scheme://[user:password@]host:port
// where scheme is http or socks5. Errors never contain the proxy password.
func ParseProxy(raw string) (*url.URL, error) {
	invalid := func(reason string) error {
		return fmt.Errorf("invalid proxy %q: %s", RedactProxy(raw), reason)
	}
	if !strings.Contains(raw, "://") {
		return nil, invalid("missing scheme (allowed: http://, socks5://)")
	}
	u, err := url.Parse(raw)
	if err != nil {
		// url.Parse errors quote the raw input, which may hold the password.
		return nil, invalid("malformed URL")
	}
	switch u.Scheme {
	case "http", "socks5":
	default:
		return nil, invalid(fmt.Sprintf("unsupported scheme %q (allowed: http://, socks5://)", u.Scheme))
	}
	if u.Opaque != "" || u.Hostname() == "" {
		return nil, invalid("missing host")
	}
	port := u.Port()
	if port == "" {
		return nil, invalid("missing port")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return nil, invalid("invalid port")
	}
	if u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, invalid("path, query and fragment are not allowed")
	}
	return u, nil
}

// RedactProxy hides the password in a proxy URL, even an unparsable one.
func RedactProxy(raw string) string {
	// Opaque URLs ("user:pass@host:1" parses as scheme "user") are not
	// redacted by url.URL.Redacted, so they take the manual path.
	if u, err := url.Parse(raw); err == nil && u.Opaque == "" {
		return u.Redacted()
	}
	at := strings.LastIndex(raw, "@")
	if at < 0 {
		return raw
	}
	start := 0
	if i := strings.Index(raw, "://"); i >= 0 && i < at {
		start = i + len("://")
	}
	user, _, _ := strings.Cut(raw[start:at], ":")
	return raw[:start] + user + ":xxxxx" + raw[at:]
}

var sizeUnits = []struct {
	suffix string
	mult   int64
}{
	{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"GiB", 1 << 30},
	{"KB", 1000}, {"MB", 1000 * 1000}, {"GB", 1000 * 1000 * 1000},
	{"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30},
	{"B", 1},
}

// ParseSize parses sizes like "10MiB", "512KB", "1048576".
func ParseSize(s string) (int64, error) {
	str := strings.TrimSpace(s)
	mult := int64(1)
	for _, u := range sizeUnits {
		if strings.HasSuffix(str, u.suffix) {
			str, mult = strings.TrimSpace(strings.TrimSuffix(str, u.suffix)), u.mult
			break
		}
	}
	n, err := strconv.ParseInt(str, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid size %q (examples: 10MiB, 512KB, 1048576)", s)
	}
	return n * mult, nil
}
