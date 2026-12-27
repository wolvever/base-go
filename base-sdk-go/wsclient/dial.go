// Package wsclient opens outbound WebSocket connections. Callers own framing.
package wsclient

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Config sets the WebSocket endpoint and upgrade options.
type Config struct {
	URL       string
	Header    http.Header
	TLSConfig *tls.Config
	Signer    func(*http.Request) error

	// Dial supplies a connected stream, including TLS when needed.
	// It must honor its context. An empty URL with Dial uses ws://localhost/.
	Dial func(context.Context) (net.Conn, error)
	// If set, the server must select one of these protocols in the upgrade.
	Subprotocols []string
}

// Conn holds the upgraded socket. Read frames through Reader to include
// any bytes that arrived in the same packet as the HTTP response.
type Conn struct {
	Conn        net.Conn
	Reader      *bufio.Reader
	Subprotocol string
}

// Dial uses ctx for both connection and upgrade, with a 30-second timeout
// when ctx has no deadline. The caller closes Conn after a successful upgrade.
func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	if ctx == nil {
		return nil, errors.New("WebSocket dial context is required")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.URL == "" && cfg.Dial != nil {
		cfg.URL = "ws://localhost/"
	}
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("invalid WebSocket URL")
	}
	switch u.Scheme {
	case "wss", "https":
		u.Scheme = "https"
	case "ws", "http":
		u.Scheme = "http"
	default:
		return nil, errors.New("unsupported WebSocket URL scheme")
	}
	req, err := request(ctx, u, cfg)
	if err != nil {
		return nil, err
	}
	var nc net.Conn
	if cfg.Dial != nil {
		nc, err = cfg.Dial(ctx)
	} else {
		port := u.Port()
		if u.Scheme == "https" {
			if port == "" {
				port = "443"
			}
			d := tls.Dialer{Config: cfg.TLSConfig}
			nc, err = d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
		} else {
			if port == "" {
				port = "80"
			}
			var d net.Dialer
			nc, err = d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
		}
	}
	if err != nil {
		if nc != nil {
			_ = nc.Close()
		}
		return nil, err
	}
	if nc == nil {
		return nil, errors.New("WebSocket dial returned no connection")
	}

	// Cancellation must interrupt a peer that stops reading or never replies.
	// Join a running callback so it cannot close a socket we have handed off.
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = nc.Close()
		close(done)
	})
	conn, err := upgrade(nc, req, cfg.Subprotocols)
	if !stop() {
		<-done
		return nil, ctx.Err()
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = nc.Close()
		return nil, err
	}
	return conn, nil
}

func request(ctx context.Context, u *url.URL, cfg Config) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid WebSocket request")
	}
	for k, values := range cfg.Header {
		switch strings.ToLower(k) {
		case "host", "upgrade", "connection", "content-length", "transfer-encoding",
			"sec-websocket-key", "sec-websocket-version", "sec-websocket-protocol", "sec-websocket-extensions":
			return nil, fmt.Errorf("reserved WebSocket header %q", k)
		}
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", base64.StdEncoding.EncodeToString(nonce[:]))
	if len(cfg.Subprotocols) > 0 {
		for i, p := range cfg.Subprotocols {
			// A subprotocol uses the HTTP token grammar, as does a method.
			if _, err := http.NewRequest(p, "/", nil); p == "" || err != nil || slices.Contains(cfg.Subprotocols[:i], p) {
				return nil, errors.New("invalid or duplicate WebSocket subprotocol")
			}
		}
		req.Header.Set("Sec-WebSocket-Protocol", strings.Join(cfg.Subprotocols, ", "))
	}
	if cfg.Signer != nil {
		if err := cfg.Signer(req); err != nil {
			return nil, err
		}
	}
	return req, nil
}

func upgrade(nc net.Conn, req *http.Request, protocols []string) (*Conn, error) {
	if err := req.Write(nc); err != nil {
		return nil, err
	}
	// Bound the HTTP response only. Frames can be larger than the header.
	input := &io.LimitedReader{R: nc, N: 64 << 10}
	br := bufio.NewReaderSize(input, 64<<10)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		// Dial closes the socket. Draining an error body could stall the dial.
		return nil, fmt.Errorf("websocket upgrade HTTP %d", resp.StatusCode)
	}
	if !hasToken(resp.Header, "Connection", "Upgrade") || !hasToken(resp.Header, "Upgrade", "websocket") {
		return nil, errors.New("invalid WebSocket upgrade headers")
	}
	key := req.Header.Get("Sec-WebSocket-Key")
	digest := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if got := resp.Header.Values("Sec-WebSocket-Accept"); len(got) != 1 || got[0] != base64.StdEncoding.EncodeToString(digest[:]) {
		return nil, errors.New("websocket accept mismatch")
	}
	if len(resp.Header.Values("Sec-WebSocket-Extensions")) != 0 {
		return nil, errors.New("unexpected WebSocket extension")
	}
	selected := resp.Header.Values("Sec-WebSocket-Protocol")
	if len(protocols) != 0 || len(selected) != 0 {
		if len(selected) != 1 || !slices.Contains(protocols, selected[0]) {
			return nil, errors.New("invalid WebSocket subprotocol selection")
		}
	}
	input.N = 1<<63 - 1
	return &Conn{Conn: nc, Reader: br, Subprotocol: resp.Header.Get("Sec-WebSocket-Protocol")}, nil
}

func hasToken(h http.Header, key, token string) bool {
	for _, v := range h.Values(key) {
		for _, s := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(s), token) {
				return true
			}
		}
	}
	return false
}
