package bce

import (
	"context"
	"net/http"
	"testing"
)

func BenchmarkBCEV2Sign(b *testing.B) {
	cfg := Config{AccessKeyID: "test-access", SecretAccessKey: "test-secret", Region: "bj", Service: "miaoda"}
	for _, mode := range []string{"cached", "new-signer", "cached-provider"} {
		b.Run(mode, func(b *testing.B) {
			cfg := cfg
			if mode == "cached-provider" {
				creds := Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey}
				cfg.AccessKeyID, cfg.SecretAccessKey = "", ""
				cfg.CredentialProvider = func(context.Context) (Credentials, error) { return creds, nil }
			}
			signer, err := NewSigner(cfg)
			if err != nil {
				b.Fatal(err)
			}
			req, _ := http.NewRequest(http.MethodPost, "https://example.test/api/v1/versions?clientToken=example", nil)
			req.Header.Set("Version", "v1")
			req.Header.Set("Content-Type", "application/json")
			if err := signer(req); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if mode == "new-signer" {
					signer, err = NewSigner(cfg)
					if err != nil {
						b.Fatal(err)
					}
				}
				if err := signer(req); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
