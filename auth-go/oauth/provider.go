// Package oauth supports device authorization and browser PKCE with trusted issuers.
package oauth

import (
	"context"
	auth "github.com/wolvever/base-go/auth-go"
	"golang.org/x/oauth2"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider binds one public client to one issuer.
type Provider struct {
	Config        oauth2.Config
	Client        *http.Client
	RevocationURL string
}

// Discover loads metadata for a configured issuer. No endpoint comes from an access token.
func Discover(ctx context.Context, client *http.Client, issuer, id string, scopes []string) (Provider, error) {
	if !auth.TrustedURL(issuer) || strings.Contains(issuer, "?") || id == "" {
		return Provider{}, auth.ErrDenied
	}
	r, e := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(issuer, "/")+"/.well-known/openid-configuration", nil)
	var m struct {
		Issuer  string
		Device  string `json:"device_authorization_endpoint"`
		Token   string `json:"token_endpoint"`
		Browser string `json:"authorization_endpoint"`
		Revoke  string `json:"revocation_endpoint"`
	}
	if e != nil || auth.JSON(client, r, &m) != nil || m.Issuer != issuer || !auth.TrustedURL(m.Token) || m.Device == "" && m.Browser == "" {
		return Provider{}, auth.ErrDenied
	}
	for _, s := range []string{m.Device, m.Browser, m.Revoke} {
		if s != "" && !auth.TrustedURL(s) {
			return Provider{}, auth.ErrDenied
		}
	}
	return Provider{Config: oauth2.Config{ClientID: id, Scopes: scopes, Endpoint: oauth2.Endpoint{AuthURL: m.Browser, DeviceAuthURL: m.Device, TokenURL: m.Token, AuthStyle: oauth2.AuthStyleInParams}}, Client: auth.Client(client), RevocationURL: m.Revoke}, nil
}

// Begin returns the verification link and device code.
func (p Provider) Begin(ctx context.Context) (*oauth2.DeviceAuthResponse, error) {
	if !auth.TrustedURL(p.Config.Endpoint.DeviceAuthURL) {
		return nil, auth.ErrDenied
	}
	v := url.Values{"client_id": {p.Config.ClientID}, "scope": {strings.Join(p.Config.Scopes, " ")}}
	r, e := http.NewRequestWithContext(ctx, "POST", p.Config.Endpoint.DeviceAuthURL, strings.NewReader(v.Encode()))
	if e != nil {
		return nil, auth.ErrDenied
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	d := new(oauth2.DeviceAuthResponse)
	e = auth.JSON(p.Client, r, d)
	if e != nil || !auth.TrustedURL(d.VerificationURI) || d.VerificationURIComplete != "" && !auth.TrustedURL(d.VerificationURIComplete) || !validCode(d) {
		return nil, auth.ErrDenied
	}
	return d, nil
}

func validCode(d *oauth2.DeviceAuthResponse) bool {
	return d != nil && d.DeviceCode != "" && d.UserCode != "" && d.Expiry.After(time.Now()) && d.Interval >= 0 && d.Interval <= 300
}

// Wait polls until the user consents, cancels or the code expires.
func (p Provider) Wait(ctx context.Context, d *oauth2.DeviceAuthResponse) (*oauth2.Token, error) {
	if !validCode(d) || !auth.TrustedURL(p.Config.Endpoint.TokenURL) {
		return nil, auth.ErrDenied
	}
	t, e := p.Config.DeviceAccessToken(context.WithValue(ctx, oauth2.HTTPClient, auth.Client(p.Client)), d)
	if e != nil || !t.Valid() || !strings.EqualFold(t.Type(), "Bearer") {
		return nil, auth.ErrDenied
	}
	return t, nil
}
