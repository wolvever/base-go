package wsclient

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func switching(r *http.Request) string {
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(sum[:]) + "\r\n"
}

func TestDialTLSBufferedDataAndProtocol(t *testing.T) {
	const want = "worker.v1"
	payload := "first" + strings.Repeat("x", 96<<10)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/worker/ws?test=1" || r.Header.Get("Authorization") != "Bearer test" ||
			r.Header.Get("X-Worker") != "abc" || r.Header.Get("Sec-WebSocket-Protocol") != "worker.v2, worker.v1" {
			t.Errorf("invalid upgrade at %s, header %v", r.RequestURI, r.Header)
			http.Error(w, "incorrect request", http.StatusBadRequest)
			return
		}
		nc, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer nc.Close()
		_ = nc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.WriteString(nc, switching(r)+"Sec-WebSocket-Protocol: "+want+"\r\n\r\n"+payload); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	headers := http.Header{"X-Worker": {"abc"}}
	c, err := Dial(ctx, Config{
		URL:    "wss" + strings.TrimPrefix(srv.URL, "https") + "/worker/ws?test=1",
		Header: headers, TLSConfig: srv.Client().Transport.(*http.Transport).TLSClientConfig,
		Subprotocols: []string{"worker.v2", want},
		Signer: func(r *http.Request) error {
			r.Header.Set("Authorization", "Bearer test")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Conn.Close()
	cancel() // The dial context must no longer own the socket.
	if c.Subprotocol != want || len(headers) != 1 {
		t.Fatalf("selected %q, caller headers %v", c.Subprotocol, headers)
	}
	_ = c.Conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, err := io.ReadAll(c.Reader)
	if err != nil || string(got) != payload {
		t.Fatalf("read %d of %d bytes, err %v", len(got), len(payload), err)
	}
}

func TestDialFailedUpgradeClosesSocket(t *testing.T) {
	for _, tc := range []struct {
		name     string
		offer    []string
		response string
	}{
		{"reject", nil, "HTTP/1.1 401 Unauthorized\r\nContent-Length: 10\r\n\r\n"},
		{"unsolicited", nil, "Sec-WebSocket-Protocol: test\r\n"},
		{"missing", []string{"test"}, ""},
		{"unknown", []string{"test"}, "Sec-WebSocket-Protocol: other\r\n"},
		{"duplicate", []string{"test"}, "Sec-WebSocket-Protocol: test\r\nSec-WebSocket-Protocol: test\r\n"},
		{"bad accept", nil, "Sec-WebSocket-Accept: wrong\r\n"},
		{"extension", nil, "Sec-WebSocket-Extensions: compression\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, peer := net.Pipe()
			defer peer.Close()
			defer client.Close()
			_ = peer.SetDeadline(time.Now().Add(4 * time.Second))
			done := make(chan error, 1)
			go func() {
				r, err := http.ReadRequest(bufio.NewReader(peer))
				if err != nil {
					done <- err
					return
				}
				reply := tc.response
				if !strings.HasPrefix(reply, "HTTP/") {
					reply = switching(r) + reply + "\r\n"
				}
				if _, err := io.WriteString(peer, reply); err != nil {
					done <- err
					return
				}
				var b [1]byte
				_, err = peer.Read(b[:])
				done <- err
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, err := Dial(ctx, Config{Dial: func(context.Context) (net.Conn, error) { return client, nil }, Subprotocols: tc.offer})
			if err == nil || ctx.Err() != nil {
				t.Errorf("expected handshake failure, got %v", err)
			}
			if err := <-done; !errors.Is(err, io.EOF) {
				t.Errorf("socket not closed after failed handshake: %v", err)
			}
		})
	}
}

func TestDialCancellationInterruptsRead(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	defer client.Close()
	_ = peer.SetDeadline(time.Now().Add(3 * time.Second))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Dial(ctx, Config{Dial: func(context.Context) (net.Conn, error) { return client, nil }})
		done <- err
	}()
	if _, err := http.ReadRequest(bufio.NewReader(peer)); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not unblock the pending handshake")
	}
}

func TestDialRejectsInvalidOfferBeforeOpeningSocket(t *testing.T) {
	for _, offer := range [][]string{{""}, {"a, b"}, {"a", "a"}, {"a\r\nX: b"}} {
		_, err := Dial(context.Background(), Config{
			Subprotocols: offer,
			Dial: func(context.Context) (net.Conn, error) {
				t.Errorf("opened socket for bad protocol list %q", offer)
				return nil, fmt.Errorf("unexpected dial")
			},
		})
		if err == nil {
			t.Errorf("accepted invalid protocol list %q", offer)
		}
	}
}

func TestDialTimeoutStopsStalledWrite(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(3 * time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := Dial(ctx, Config{Dial: func(context.Context) (net.Conn, error) { return client, nil }})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("dial error = %v", err)
	}
	_ = peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("timeout left connection open: %v", err)
	}
}
