// Package bceiam verifies bearer tokens with BCE IAM.
package bceiam

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	auth "github.com/wolvever/base-go/auth-go"
)

// Verifier binds one versioned BCE IAM endpoint to its console credential.
type Verifier struct {
	Endpoint string
	Console  auth.CredentialProvider
	Client   *http.Client
}

// Authenticate checks the bearer key. Apply the service's IAM policy separately.
func (v Verifier) Authenticate(ctx context.Context, r *http.Request) (auth.Identity, error) {
	key, e := auth.Bearer(r)
	u, err := url.Parse(v.Endpoint)
	if e != nil || err != nil || !auth.TrustedURL(v.Endpoint) || u.RawQuery != "" || v.Console == nil {
		return auth.Identity{}, auth.ErrDenied
	}
	console, e := v.Console.Token(ctx)
	if errors.Is(e, auth.ErrUnavailable) {
		return auth.Identity{}, auth.ErrUnavailable
	}
	if e != nil || !auth.Valid(console.AccessToken) || !console.ExpiresAt.IsZero() && !console.ExpiresAt.After(time.Now()) {
		return auth.Identity{}, auth.ErrDenied
	}
	b, e := json.Marshal(map[string]map[string]string{"auth": {"bearerToken": "Bearer " + key}})
	if e != nil {
		return auth.Identity{}, auth.ErrDenied
	}
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(v.Endpoint, "/")+"/BCE-BEARER/authn", bytes.NewReader(b))
	if e != nil {
		return auth.Identity{}, auth.ErrDenied
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Auth-Token", console.AccessToken)
	resp, e := auth.Client(v.Client).Do(req)
	if e != nil {
		return auth.Identity{}, auth.ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return auth.Identity{}, auth.ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Subject-Token") == "" {
		return auth.Identity{}, auth.ErrDenied
	}
	var data struct {
		Token struct {
			User struct {
				ID     string `json:"id"`
				Domain struct {
					ID string `json:"id"`
				} `json:"domain"`
			} `json:"user"`
			ExpiresAt time.Time `json:"expires_at"`
		} `json:"token"`
	}
	body, e := io.ReadAll(io.LimitReader(resp.Body, 1048577))
	if e != nil {
		return auth.Identity{}, auth.ErrUnavailable
	}
	if len(body) > 1048576 || json.Unmarshal(body, &data) != nil {
		return auth.Identity{}, auth.ErrDenied
	}
	t := data.Token
	if t.User.ID == "" || !t.ExpiresAt.After(time.Now()) {
		return auth.Identity{}, auth.ErrDenied
	}
	return auth.Identity{Issuer: v.Endpoint, Subject: t.User.ID, Tenant: t.User.Domain.ID, ExpiresAt: t.ExpiresAt}, nil
}
