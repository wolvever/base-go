package basesdk

import (
	"errors"
	"net/http"
)

func isCredential(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r <= ' ' || r > '~' {
			return false
		}
	}
	return true
}

// NewBearerSigner sets the Authorization header on each API attempt.
func NewBearerSigner(token string) (Signer, error) {
	if !isCredential(token) {
		return nil, errors.New("a valid bearer token is required")
	}
	authorization := "Bearer " + token
	return func(req *http.Request) error {
		if req == nil {
			return errors.New("bearer authentication requires an HTTP request")
		}
		if req.Header == nil {
			req.Header = make(http.Header)
		}
		req.Header.Set("Authorization", authorization)
		return nil
	}, nil
}
