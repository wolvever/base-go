package basesdk

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

type tokenKey struct{}
type stepKey struct{}

// NewClientToken generates a random idempotency token.
func NewClientToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// ValidateClientToken accepts an omitted token or up to 64 printable ASCII bytes.
func ValidateClientToken(s string) error {
	if len(s) > 64 {
		return fmt.Errorf("clientToken exceeds 64 bytes")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 32 || s[i] > 126 {
			return fmt.Errorf("clientToken must contain printable ASCII only")
		}
	}
	return nil
}

// WithClientToken stores an idempotency token in the returned context.
func WithClientToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, tokenKey{}, token)
}

// ClientToken returns the token stored in ctx or an empty string.
func ClientToken(ctx context.Context) string { v, _ := ctx.Value(tokenKey{}).(string); return v }

// WithStep identifies repeated calls to the same operation without exposing paths.
func WithStep(ctx context.Context, name string) context.Context {
	sum := sha256.Sum256([]byte(StepID(ctx) + "\x00" + name))
	return context.WithValue(ctx, stepKey{}, hex.EncodeToString(sum[:]))
}

// StepID returns the step ID stored in ctx or an empty string.
func StepID(ctx context.Context) string { v, _ := ctx.Value(stepKey{}).(string); return v }
