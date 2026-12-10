package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// proxyError marks a failure to reach or authenticate with the proxy itself,
// as opposed to a failure of the PrivateBin instance behind it.
type proxyError struct {
	err error
}

func (e *proxyError) Error() string { return e.err.Error() }
func (e *proxyError) Unwrap() error { return e.err }

// proxyTransport routes every request through proxy and tags proxy failures
// with *proxyError so the caller can report them (spec proxy.md §6).
type proxyTransport struct {
	base *http.Transport
}

func newProxyTransport(proxy *url.URL) *proxyTransport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	// An explicit proxy wins over HTTPS_PROXY / NO_PROXY (spec proxy.md §4).
	t.Proxy = http.ProxyURL(proxy)
	t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, res *http.Response) error {
		if res.StatusCode != http.StatusOK {
			return &proxyError{err: fmt.Errorf("CONNECT rejected: %s", res.Status)}
		}
		return nil
	}
	return &proxyTransport{base: t}
}

func (t *proxyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.base.RoundTrip(req)
	if err != nil {
		var pe *proxyError
		var opErr *net.OpError
		if !errors.As(err, &pe) && errors.As(err, &opErr) &&
			(opErr.Op == "proxyconnect" || strings.HasPrefix(opErr.Op, "socks ")) {
			err = &proxyError{err: err}
		}
		return nil, err
	}
	// Plain-http targets are forwarded without CONNECT, so a proxy auth
	// failure arrives as an ordinary response.
	if res.StatusCode == http.StatusProxyAuthRequired {
		_ = res.Body.Close()
		return nil, &proxyError{err: fmt.Errorf("proxy rejected request: %s", res.Status)}
	}
	return res, nil
}
