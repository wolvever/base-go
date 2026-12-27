package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrUnavailable indicates a temporary authority failure. Retry only safe lookups.
var ErrUnavailable = errors.New("credential authority unavailable")

// Remote validates access tokens at a configured resource authority.
type Remote struct {
	Endpoint, Issuer, Audience, ClientID, Secret string
	Client                                       *http.Client
}

// TrustedURL permits only explicit TLS destinations.
func TrustedURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

// Client returns a copy with redirects disabled.
func Client(base *http.Client) *http.Client {
	c := http.Client{}
	if base != nil {
		c = *base
	}
	if c.Timeout == 0 {
		c.Timeout = 10 * time.Second
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// JSON issues one HTTPS request without exposing upstream error bodies.
func JSON(c *http.Client, r *http.Request, out any) error {
	if r == nil || !TrustedURL(r.URL.String()) {
		return ErrDenied
	}
	res, e := Client(c).Do(r)
	if e != nil {
		return ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 || res.StatusCode == 429 {
		return ErrUnavailable
	}
	if res.StatusCode != 200 {
		return ErrDenied
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if e != nil || len(data) > 1<<20 || json.Unmarshal(data, out) != nil {
		return ErrDenied
	}
	return nil
}

// Authenticate checks active status, issuer, audience and expiry at an OAuth introspection endpoint.
func (p Remote) Authenticate(ctx context.Context, r *http.Request) (Identity, error) {
	t, e := Bearer(r)
	if e != nil || p.Issuer == "" || p.Audience == "" || p.ClientID == "" || p.Secret == "" {
		return Identity{}, ErrDenied
	}
	req, e := http.NewRequestWithContext(ctx, "POST", p.Endpoint, strings.NewReader(url.Values{"token": {t}, "token_type_hint": {"access_token"}}.Encode()))
	if e != nil {
		return Identity{}, ErrDenied
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(p.ClientID, p.Secret)
	var data struct {
		Active          bool
		Iss, Sub, Scope string
		Client          string `json:"client_id"`
		Exp, Nbf        int64
		TokenType       string `json:"token_type"`
		Use             string `json:"token_use"`
		Aud             json.RawMessage
	}
	if err := JSON(p.Client, req, &data); err != nil {
		return Identity{}, err
	}
	now := time.Now().Unix()
	if !data.Active || data.Iss != p.Issuer || data.Sub == "" || data.Nbf > now || data.Exp <= now ||
		data.TokenType != "" && !strings.EqualFold(data.TokenType, "bearer") || data.Use != "" && data.Use != "access" {
		return Identity{}, ErrDenied
	}
	var a []string
	var single string
	if json.Unmarshal(data.Aud, &single) == nil {
		a = []string{single}
	} else if json.Unmarshal(data.Aud, &a) != nil {
		return Identity{}, ErrDenied
	}
	for _, s := range a {
		if s == p.Audience {
			return Identity{Issuer: data.Iss, Subject: data.Sub, Scopes: strings.Fields(data.Scope), ClientID: data.Client, ExpiresAt: time.Unix(data.Exp, 0)}, nil
		}
	}
	return Identity{}, ErrDenied
}
