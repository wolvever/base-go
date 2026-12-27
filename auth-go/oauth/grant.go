package oauth

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	auth "github.com/wolvever/base-go/auth-go"
	"golang.org/x/oauth2"
)

// BrowserURL starts the authorization code flow. Keep state and verifier local.
func (p Provider) BrowserURL(state, verifier string) (string, error) {
	if !auth.TrustedURL(p.Config.Endpoint.AuthURL) || state == "" || len(verifier) < 43 || len(verifier) > 128 {
		return "", auth.ErrDenied
	}
	return p.Config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), nil
}

// Exchange completes a browser grant after the caller verifies the returned state.
func (p Provider) Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error) {
	if !auth.TrustedURL(p.Config.Endpoint.TokenURL) || code == "" || len(verifier) < 43 || len(verifier) > 128 {
		return nil, auth.ErrDenied
	}
	t, err := p.Config.Exchange(context.WithValue(ctx, oauth2.HTTPClient, auth.Client(p.Client)), code, oauth2.VerifierOption(verifier))
	if err != nil || !t.Valid() || !strings.EqualFold(t.Type(), "Bearer") {
		return nil, auth.ErrDenied
	}
	return t, nil
}

// Refresh exchanges a single-use refresh token once. An ambiguous outcome requires login.
func (p Provider) Refresh(ctx context.Context, refresh string) (*oauth2.Token, error) {
	if !auth.TrustedURL(p.Config.Endpoint.TokenURL) || refresh == "" {
		return nil, auth.ErrDenied
	}
	cfg := p.Config
	cfg.Endpoint.AuthStyle = oauth2.AuthStyleInParams
	t, err := cfg.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, auth.Client(p.Client)), &oauth2.Token{RefreshToken: refresh}).Token()
	if err != nil || !t.Valid() || !strings.EqualFold(t.Type(), "Bearer") {
		return nil, auth.ErrRotationUnknown
	}
	return t, nil
}

// Revoke invalidates a refresh token at the configured provider.
func (p Provider) Revoke(ctx context.Context, refresh string) error {
	if !auth.TrustedURL(p.RevocationURL) || refresh == "" {
		return auth.ErrDenied
	}
	v := url.Values{"token": {refresh}, "token_type_hint": {"refresh_token"}, "client_id": {p.Config.ClientID}}
	r, e := http.NewRequestWithContext(ctx, "POST", p.RevocationURL, strings.NewReader(v.Encode()))
	if e != nil {
		return auth.ErrDenied
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := auth.Client(p.Client).Do(r)
	if e != nil {
		return auth.ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return auth.ErrDenied
	}
	return nil
}
