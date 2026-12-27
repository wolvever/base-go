package wsclient

import "net/http"

// NewUpgradeClient copies base and disables redirects for WebSocket upgrades.
// A nil base uses a fresh client. The signer runs on a private copy of
// each upgrade request, including reconnects. A nil signer sends it unchanged.
func NewUpgradeClient(base *http.Client, sign func(*http.Request) error) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	client := *base
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if sign != nil {
		next := client.Transport
		if next == nil {
			next = http.DefaultTransport
		}
		client.Transport = upgradeTransport{next, sign}
	}
	return &client
}

type upgradeTransport struct {
	next http.RoundTripper
	sign func(*http.Request) error
}

func (t upgradeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if err := t.sign(req); err != nil {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, err
	}
	return t.next.RoundTrip(req)
}
