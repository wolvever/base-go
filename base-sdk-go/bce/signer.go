// Package bce implements Baidu Cloud authentication for the base SDK.
package bce

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	basesdk "github.com/wolvever/base-go/base-sdk-go"
)

// Config selects credentials and the scope for BCE V2 signing.
type Config struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	Region          string
	Service         string
	// CredentialProvider supplies rotating credentials in place of static keys
	// and SessionToken.
	CredentialProvider CredentialProvider

	// Now defaults to time.Now.
	Now func() time.Time
}

// NewSigner implements Baidu AI Cloud's header-based BCE V2 authentication.
// https://cloud.baidu.com/doc/Reference/s/hjwvz1y4f/
func NewSigner(cfg Config) (basesdk.Signer, error) {
	if !isScopePart(cfg.Region) || !isScopePart(cfg.Service) ||
		cfg.Region != strings.ToLower(cfg.Region) || cfg.Service != strings.ToLower(cfg.Service) {
		return nil, errors.New("BCE V2 requires lowercase region and service identifiers")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	static := &signingCredentials{Credentials: Credentials{
		AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey, SessionToken: cfg.SessionToken,
	}}
	var cache *credentialCache
	if cfg.CredentialProvider != nil {
		if cfg.AccessKeyID != "" || cfg.SecretAccessKey != "" || cfg.SessionToken != "" {
			return nil, errors.New("specify either static BCE credentials or a credential provider")
		}
		cache = &credentialCache{provider: cfg.CredentialProvider, now: cfg.Now}
	} else if err := validateCredentials(static.Credentials); err != nil {
		return nil, err
	}
	scope := "/" + cfg.Region + "/" + cfg.Service
	return func(req *http.Request) error {
		if req == nil || req.URL == nil || req.Method == "" {
			return errors.New("BCE V2 requires an HTTP request with a method and target URL")
		}
		creds := static
		if cache != nil {
			var err error
			creds, err = cache.get(req.Context())
			if err != nil {
				return fmt.Errorf("retrieve BCE credentials: %w", err)
			}
		}
		if req.Header == nil {
			req.Header = make(http.Header)
		}

		now := cfg.Now().UTC()
		if !creds.ExpiresAt.IsZero() && !creds.ExpiresAt.After(now) {
			return errors.New("BCE credentials expired before signing")
		}
		req.Header.Set("X-Bce-Date", now.Format(time.RFC3339))
		if creds.SessionToken != "" {
			req.Header.Set("X-Bce-Security-Token", creds.SessionToken)
		} else if cache != nil {
			req.Header.Del("X-Bce-Security-Token")
		}

		canonical, signed, err := canonicalBCERequest(req)
		if err != nil {
			return err
		}
		key := creds.signingKey(now.Format("20060102"), scope)
		signature := bceHMAC(key.key, canonical)
		req.Header.Set("Authorization", key.prefix+"/"+signed+"/"+signature)
		return nil
	}, nil
}

func isScopePart(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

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

func canonicalBCERequest(req *http.Request) (string, string, error) {
	path := req.URL.Path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	path = strings.ReplaceAll(bceEncode(path), "%2F", "/")

	params, err := url.ParseQuery(req.URL.RawQuery)
	if err != nil {
		return "", "", fmt.Errorf("invalid BCE query: %w", err)
	}
	query := make([]string, 0, len(params))
	for name, values := range params {
		if name == "authorization" {
			continue
		}
		for _, value := range values {
			query = append(query, bceEncode(name)+"="+bceEncode(value))
		}
	}
	sort.Strings(query)

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	if !isCredential(host) {
		return "", "", errors.New("BCE V2 requires an ASCII request host")
	}
	headers := map[string]string{"host": host}
	if req.ContentLength > 0 {
		headers["content-length"] = strconv.FormatInt(req.ContentLength, 10)
	}
	for name, values := range req.Header {
		name = strings.ToLower(name)
		if !strings.HasPrefix(name, "x-bce-") && name != "content-type" &&
			name != "content-md5" && name != "version" && name != "x-space-id" {
			continue
		}
		if len(values) == 0 {
			continue
		}
		if _, duplicate := headers[name]; duplicate || len(values) != 1 {
			return "", "", fmt.Errorf("BCE signed header %s must have one value", name)
		}
		if value := strings.TrimSpace(values[0]); value != "" {
			headers[name] = value
		}
	}

	names := make([]string, 0, len(headers))
	lines := make([]string, 0, len(headers))
	for name, value := range headers {
		names = append(names, name)
		lines = append(lines, bceEncode(name)+":"+bceEncode(value))
	}
	sort.Strings(names)
	sort.Strings(lines)
	canonical := strings.Join([]string{
		strings.ToUpper(req.Method),
		path,
		strings.Join(query, "&"),
		strings.Join(lines, "\n"),
	}, "\n")
	return canonical, strings.Join(names, ";"), nil
}

func bceEncode(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

func bceHMAC(key, value string) string {
	digest := hmac.New(sha256.New, []byte(key))
	_, _ = digest.Write([]byte(value))
	return hex.EncodeToString(digest.Sum(nil))
}
