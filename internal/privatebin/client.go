package privatebin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"privatebin-cli/internal/base58"
)

// maxResponseSize caps how much of a server response is read.
const maxResponseSize = 1 << 20

// Paste is the plaintext paste and its options.
type Paste struct {
	Content   string
	Password  string
	Expire    Expire
	Formatter Formatter
	Burn      bool
}

// Result describes a created paste.
type Result struct {
	ID          string `json:"id"`
	DeleteToken string `json:"deletetoken"`
	URL         string `json:"url"`
	DeleteURL   string `json:"delete_url"`
	Expire      Expire `json:"expire"`
}

// APIError is returned when the server answers with status 1.
type APIError struct {
	Message string
}

func (e *APIError) Error() string {
	return "server error: " + e.Message
}

// NetworkError wraps transport failures and unexpected HTTP responses.
type NetworkError struct {
	Err error
}

func (e *NetworkError) Error() string { return e.Err.Error() }
func (e *NetworkError) Unwrap() error { return e.Err }

// Client talks to a PrivateBin instance.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	// Rand is the randomness source; nil means crypto/rand.
	Rand io.Reader
}

// NormalizeBaseURL validates an instance URL and strips query and fragment.
// Only https is accepted, except plain http for localhost (local testing).
func NormalizeBaseURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid url %q: %w", raw, err)
	}
	if u.Host == "" {
		return "", fmt.Errorf("invalid url %q: missing host", raw)
	}
	switch u.Scheme {
	case "https":
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", fmt.Errorf("invalid url %q: https is required (http only for localhost)", raw)
		}
	default:
		return "", fmt.Errorf("invalid url %q: https is required", raw)
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.RawFragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

type createRequest struct {
	V     int             `json:"v"`
	Adata json.RawMessage `json:"adata"`
	CT    string          `json:"ct"`
	Meta  createMeta      `json:"meta"`
}

type createMeta struct {
	Expire Expire `json:"expire"`
}

type createResponse struct {
	Status      int    `json:"status"`
	Message     string `json:"message"`
	ID          string `json:"id"`
	DeleteToken string `json:"deletetoken"`
}

// Create encrypts and uploads a paste.
func (c *Client) Create(ctx context.Context, p Paste) (*Result, error) {
	base, err := NormalizeBaseURL(c.BaseURL)
	if err != nil {
		return nil, err
	}
	rnd := c.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	enc, err := encrypt(p.Content, p.Password, p.Formatter, p.Burn, rnd)
	if err != nil {
		return nil, fmt.Errorf("encrypt: %w", err)
	}
	body, err := json.Marshal(createRequest{V: 2, Adata: enc.adata, CT: enc.ct, Meta: createMeta{Expire: p.Expire}})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Requested-With", "JSONHttpRequest")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, &NetworkError{Err: err}
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return nil, &NetworkError{Err: fmt.Errorf("read response: %w", err)}
	}
	var cr createResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return nil, &NetworkError{Err: fmt.Errorf("unexpected response (HTTP %d): %s", resp.StatusCode, snippet(raw))}
	}
	if cr.Status != 0 {
		msg := cr.Message
		if msg == "" {
			msg = fmt.Sprintf("status %d", cr.Status)
		}
		return nil, &APIError{Message: msg}
	}
	if resp.StatusCode/100 != 2 {
		return nil, &NetworkError{Err: fmt.Errorf("unexpected HTTP status %s", resp.Status)}
	}
	if cr.ID == "" || cr.DeleteToken == "" {
		return nil, &NetworkError{Err: errors.New("server response is missing id or deletetoken")}
	}

	fragment := base58.Encode(enc.pasteKey)
	if p.Burn {
		// "-" prefix (PrivateBin > 1.7) makes the web client ask before opening,
		// so link-preview bots don't burn the paste.
		fragment = "-" + fragment
	}
	return &Result{
		ID:          cr.ID,
		DeleteToken: cr.DeleteToken,
		URL:         base + "?" + cr.ID + "#" + fragment,
		DeleteURL:   base + "?pasteid=" + url.QueryEscape(cr.ID) + "&deletetoken=" + url.QueryEscape(cr.DeleteToken),
		Expire:      p.Expire,
	}, nil
}

func snippet(b []byte) string {
	const n = 200
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}
