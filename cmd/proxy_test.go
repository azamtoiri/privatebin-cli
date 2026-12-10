package cmd

import (
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// httpProxy is a forward proxy for plain-http targets that answers itself
// instead of forwarding, recording what it saw.
type httpProxy struct {
	*httptest.Server
	mu        sync.Mutex
	targets   []string
	proxyAuth []string
}

func newHTTPProxy(t *testing.T) *httpProxy {
	t.Helper()
	p := &httpProxy{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.targets = append(p.targets, r.URL.String())
		p.proxyAuth = append(p.proxyAuth, r.Header.Get("Proxy-Authorization"))
		p.mu.Unlock()
		_, _ = io.WriteString(w, okResponse)
	}))
	t.Cleanup(p.Close)
	return p
}

func TestHTTPProxy(t *testing.T) {
	proxy := newHTTPProxy(t)
	h := newHarness(t)
	target := "http://127.0.0.1:1/"
	proxyURL := strings.Replace(proxy.URL, "http://", "http://alice:s3cret@", 1)

	if code := h.run("--url", target, "--content", "x", "--proxy", proxyURL); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	if len(proxy.targets) != 1 || proxy.targets[0] != target {
		t.Errorf("proxy saw targets %v, want %s", proxy.targets, target)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret"))
	if proxy.proxyAuth[0] != wantAuth {
		t.Errorf("Proxy-Authorization = %q, want %q", proxy.proxyAuth[0], wantAuth)
	}
	if !strings.HasPrefix(h.stdout.String(), target+"?") {
		t.Errorf("stdout = %q", h.stdout)
	}
}

func TestProxyPrecedenceFlagEnvConfig(t *testing.T) {
	flagProxy, envProxy, fileProxy := newHTTPProxy(t), newHTTPProxy(t), newHTTPProxy(t)
	h := newHarness(t)
	cfg := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(cfg, []byte("proxy: "+fileProxy.URL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.envVars["PBCLI_CONFIG"] = cfg
	args := []string{"--url", "http://127.0.0.1:1/", "--content", "x"}

	steps := []struct {
		name  string
		env   string
		extra []string
		want  *httpProxy
	}{
		{"config", "", nil, fileProxy},
		{"env beats config", envProxy.URL, nil, envProxy},
		{"flag beats env", envProxy.URL, []string{"--proxy", flagProxy.URL}, flagProxy},
		{"empty flag falls back to env", envProxy.URL, []string{"--proxy", ""}, envProxy},
	}
	for _, s := range steps {
		before := map[*httpProxy]int{flagProxy: len(flagProxy.targets), envProxy: len(envProxy.targets), fileProxy: len(fileProxy.targets)}
		h.envVars["PBCLI_PROXY"] = s.env
		if code := h.run(append(args, s.extra...)...); code != exitOK {
			t.Fatalf("%s: exit %d: %s", s.name, code, h.stderr)
		}
		for p, n := range before {
			got := len(p.targets) - n
			want := 0
			if p == s.want {
				want = 1
			}
			if got != want {
				t.Errorf("%s: proxy %s got %d requests, want %d", s.name, p.URL, got, want)
			}
		}
	}
}

func TestProxyErrors(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	deadAddr := dead.Listener.Addr().String()
	dead.Close()

	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	t.Cleanup(rejecting.Close)
	rejectingAddr := rejecting.Listener.Addr().String()

	cases := []struct {
		name, url, proxy string
		code             int
		want             string
	}{
		{"invalid scheme", "https://example.com/", "https://u:secret@h:1", exitUsage, `invalid proxy "https://u:xxxxx@h:1"`},
		{"missing port", "https://example.com/", "socks5://u:secret@h", exitUsage, "missing port"},
		{"unreachable http", "https://example.com/", "http://u:secret@" + deadAddr, exitNetwork, "proxy http://u:xxxxx@" + deadAddr + ": "},
		{"unreachable socks5", "https://example.com/", "socks5://u:secret@" + deadAddr, exitNetwork, "proxy socks5://u:xxxxx@" + deadAddr + ": "},
		{"connect rejected", "https://example.com/", "http://u:secret@" + rejectingAddr, exitNetwork, "407"},
		{"forward rejected", "http://127.0.0.1:1/", "http://u:secret@" + rejectingAddr, exitNetwork, "407"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			code := h.run("--url", c.url, "--content", "x", "--proxy", c.proxy)
			if code != c.code {
				t.Errorf("exit %d, want %d (stderr %q)", code, c.code, h.stderr)
			}
			stderr := h.stderr.String()
			if !strings.HasPrefix(stderr, "pbcli: ") || !strings.Contains(stderr, c.want) {
				t.Errorf("stderr = %q, want ...%s", stderr, c.want)
			}
			if strings.Contains(stderr, "secret") {
				t.Errorf("stderr leaks proxy password: %q", stderr)
			}
		})
	}
}

// socks5Server is a minimal RFC 1928 CONNECT-only proxy with optional
// RFC 1929 username/password auth.
type socks5Server struct {
	ln         net.Listener
	user, pass string
	mu         sync.Mutex
	dests      []string
}

func newSOCKS5Server(t *testing.T, user, pass string) *socks5Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &socks5Server{ln: ln, user: user, pass: pass}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *socks5Server) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	buf := make([]byte, 262)
	if _, err := io.ReadFull(c, buf[:2]); err != nil || buf[0] != 5 {
		return
	}
	methods := buf[2 : 2+int(buf[1])]
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}
	want := byte(0x00)
	if s.user != "" {
		want = 0x02
	}
	if !strings.ContainsRune(string(methods), rune(want)) {
		_, _ = c.Write([]byte{5, 0xff})
		return
	}
	_, _ = c.Write([]byte{5, want})
	if want == 0x02 {
		readField := func() string {
			if _, err := io.ReadFull(c, buf[:1]); err != nil {
				return ""
			}
			f := buf[1 : 1+int(buf[0])]
			_, _ = io.ReadFull(c, f)
			return string(f)
		}
		if _, err := io.ReadFull(c, buf[:1]); err != nil {
			return
		}
		u, p := readField(), readField()
		if u != s.user || p != s.pass {
			_, _ = c.Write([]byte{1, 1})
			return
		}
		_, _ = c.Write([]byte{1, 0})
	}

	if _, err := io.ReadFull(c, buf[:4]); err != nil || buf[1] != 1 {
		return
	}
	var host string
	switch buf[3] {
	case 1:
		ip := make([]byte, 4)
		_, _ = io.ReadFull(c, ip)
		host = net.IP(ip).String()
	case 3:
		_, _ = io.ReadFull(c, buf[:1])
		name := make([]byte, buf[0])
		_, _ = io.ReadFull(c, name)
		host = string(name)
	default:
		return
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(c, portBuf); err != nil {
		return
	}
	dest := net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(portBuf))))
	s.mu.Lock()
	s.dests = append(s.dests, dest)
	s.mu.Unlock()

	up, err := net.Dial("tcp", dest)
	if err != nil {
		_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer func() { _ = up.Close() }()
	_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	go func() { _, _ = io.Copy(up, c) }()
	_, _ = io.Copy(c, up)
}

func TestSOCKS5Proxy(t *testing.T) {
	for _, auth := range []bool{false, true} {
		t.Run("auth="+strconv.FormatBool(auth), func(t *testing.T) {
			srv := newFakeServer(t, okResponse)
			user, pass, cred := "", "", ""
			if auth {
				user, pass, cred = "bob", "s3cret", "bob:s3cret@"
			}
			proxy := newSOCKS5Server(t, user, pass)
			h := newHarness(t)
			h.envVars["PBCLI_PROXY"] = "socks5://" + cred + proxy.ln.Addr().String()

			if code := h.run("--url", srv.URL, "--content", "x"); code != exitOK {
				t.Fatalf("exit %d: %s", code, h.stderr)
			}
			if want := srv.Listener.Addr().String(); len(proxy.dests) != 1 || proxy.dests[0] != want {
				t.Errorf("socks dests = %v, want [%s]", proxy.dests, want)
			}
			if len(srv.requests) != 1 {
				t.Errorf("server got %d requests", len(srv.requests))
			}
		})
	}

	t.Run("wrong password", func(t *testing.T) {
		proxy := newSOCKS5Server(t, "bob", "right")
		h := newHarness(t)
		code := h.run("--url", "http://127.0.0.1:1/", "--content", "x", "--proxy", "socks5://bob:wrong@"+proxy.ln.Addr().String())
		if code != exitNetwork || !strings.Contains(h.stderr.String(), "pbcli: proxy socks5://bob:xxxxx@") || strings.Contains(h.stderr.String(), "wrong") {
			t.Errorf("exit %d, stderr %q", code, h.stderr)
		}
	})
}
