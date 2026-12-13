package totp

import (
	"encoding/base32"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The test vectors of RFC 6238, appendix B. The seeds are ASCII strings.
func TestCodeRFC6238(t *testing.T) {
	seeds := map[string]string{
		"SHA1":   "12345678901234567890",
		"SHA256": "12345678901234567890123456789012",
		"SHA512": "1234567890123456789012345678901234567890123456789012345678901234",
	}
	tests := []struct {
		unix int64
		algo string
		want string
	}{
		{59, "SHA1", "94287082"},
		{59, "SHA256", "46119246"},
		{59, "SHA512", "90693936"},
		{1111111109, "SHA1", "07081804"},
		{1111111109, "SHA256", "68084774"},
		{1111111109, "SHA512", "25091201"},
		{1111111111, "SHA1", "14050471"},
		{1234567890, "SHA1", "89005924"},
		{2000000000, "SHA1", "69279037"},
		{20000000000, "SHA1", "65353130"},
		{20000000000, "SHA512", "47863826"},
	}
	for _, tt := range tests {
		secret := base32.StdEncoding.EncodeToString([]byte(seeds[tt.algo]))
		u := "otpauth://totp/test?digits=8&algorithm=" + tt.algo + "&secret=" + url.QueryEscape(secret)
		k, err := Parse(u)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got := k.Code(time.Unix(tt.unix, 0)); got != tt.want {
			t.Errorf("%s at %d: got %s, want %s", tt.algo, tt.unix, got, tt.want)
		}
	}
}

func TestParseBareSecret(t *testing.T) {
	// "12345678901234567890" in base32, in lower case and with spaces, as
	// some setup pages show it.
	k, err := Parse("gezd gnbv gy3t qojq gezd gnbv gy3t qojq")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	// The six-digit code is the last six digits of the eight-digit vector.
	if got := k.Code(time.Unix(59, 0)); got != "287082" {
		t.Errorf("got %s, want 287082", got)
	}
}

func TestParseURLDefaults(t *testing.T) {
	k, err := Parse("otpauth://totp/Microsoft:user@example.com?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=Microsoft")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := k.Code(time.Unix(1111111109, 0)); got != "081804" {
		t.Errorf("got %s, want 081804", got)
	}
	if got := k.Remaining(time.Unix(1111111109, 0)); got != 1*time.Second {
		t.Errorf("Remaining: got %v, want 1s", got)
	}
}

func TestParseErrorsDoNotLeakTheSecret(t *testing.T) {
	for _, in := range []string{"not base32 !!!", "", "otpauth://totp/x?secret=", "otpauth://totp/x?secret=AAAA&algorithm=MD5"} {
		_, err := Parse(in)
		if err == nil {
			t.Errorf("Parse(%q): want an error", in)
			continue
		}
		if len(in) > 4 && strings.Contains(err.Error(), in) {
			t.Errorf("Parse(%q): the error quotes the input: %v", in, err)
		}
	}
}
