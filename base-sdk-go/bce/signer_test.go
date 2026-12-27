package bce

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBCEV2CanonicalRequest(t *testing.T) {
	// URI, query, and header-ordering cases from the BCE V2 reference.
	req, err := http.NewRequest(http.MethodPost,
		"https://bj.bcebos.com/example/%E6%B5%8B%E8%AF%95?text&text1=%E6%B5%8B%E8%AF%95&text10=test&authorization=ignored", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Bce-Meta-Data", " my meta data ")
	req.Header.Set("X-Bce-Meta-Data-Tag", "description")
	canonical, names, err := canonicalBCERequest(req)
	if err != nil {
		t.Fatal(err)
	}
	const want = "POST\n/example/%E6%B5%8B%E8%AF%95\ntext10=test&text1=%E6%B5%8B%E8%AF%95&text=\n" +
		"host:bj.bcebos.com\nx-bce-meta-data-tag:description\nx-bce-meta-data:my%20meta%20data"
	if canonical != want || names != "host;x-bce-meta-data;x-bce-meta-data-tag" {
		t.Fatalf("canonical:\n%s\nheaders: %s", canonical, names)
	}
}

func TestBCEV2SignatureVector(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost,
		"https://bj.bcebos.com/example/%E6%B5%8B%E8%AF%95?text&text1=%E6%B5%8B%E8%AF%95&text10=test",
		strings.NewReader("Example!"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Version", "v1")
	req.Header.Set("X-Bce-Meta-Data", "my meta data")
	req.Header.Set("X-Bce-Meta-Data-Tag", "description")
	req.Header.Set("X-Space-Id", "space-test")
	signer, err := NewSigner(Config{
		AccessKeyID: "test-access", SecretAccessKey: "test-secret",
		SessionToken: "temporary+token", Region: "bj", Service: "miaoda",
		Now: func() time.Time {
			return time.Date(2015, time.April, 27, 16, 23, 49, 0, time.FixedZone("UTC+08", 8*60*60))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := signer(req); err != nil {
		t.Fatal(err)
	}
	// Composed from the documented canonical cases. Digest computed separately
	// with Python hmac using the first digest's lowercase hexadecimal string as key.
	const want = "bce-auth-v2/test-access/20150427/bj/miaoda/" +
		"content-length;content-type;host;version;x-bce-date;x-bce-meta-data;x-bce-meta-data-tag;x-bce-security-token;x-space-id/" +
		"420f98c0b9f9f24f57f8b6eedfd50bc1790771eed5cd648fc6640e4215352e46"
	if got := req.Header.Get("Authorization"); got != want {
		t.Errorf("authorization = %q, want %q", got, want)
	}
	if req.Header.Get("X-Bce-Date") != "2015-04-27T08:23:49Z" || req.Header.Get("X-Bce-Security-Token") != "temporary+token" {
		t.Fatalf("missing signature inputs: %v", req.Header)
	}
}
