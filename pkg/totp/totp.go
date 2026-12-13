// Package totp generates the time-based one-time passwords of RFC 6238, the
// codes that Microsoft Authenticator and other authenticator apps show.
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Key is a TOTP secret with the parameters that generate its codes.
type Key struct {
	secret    []byte
	digits    int
	period    time.Duration
	algorithm func() hash.Hash
}

// Parse reads a secret in either form that an authenticator setup gives: an
// otpauth:// URL, as in the QR code, or the bare base32 secret. A URL can set
// digits, period and algorithm; anything it leaves out gets the usual default
// of 6 digits, 30 seconds and SHA1.
func Parse(s string) (*Key, error) {
	s = strings.TrimSpace(s)
	k := &Key{digits: 6, period: 30 * time.Second, algorithm: sha1.New}
	encoded := s

	if strings.HasPrefix(strings.ToLower(s), "otpauth://") {
		u, err := url.Parse(s)
		if err != nil {
			return nil, errors.New("totp: the otpauth URL does not parse")
		}
		q := u.Query()
		encoded = q.Get("secret")
		if v := q.Get("digits"); v != "" {
			d, err := strconv.Atoi(v)
			if err != nil || d < 6 || d > 10 {
				return nil, fmt.Errorf("totp: unsupported digits %q", v)
			}
			k.digits = d
		}
		if v := q.Get("period"); v != "" {
			p, err := strconv.Atoi(v)
			if err != nil || p <= 0 {
				return nil, fmt.Errorf("totp: unsupported period %q", v)
			}
			k.period = time.Duration(p) * time.Second
		}
		switch strings.ToUpper(q.Get("algorithm")) {
		case "", "SHA1":
		case "SHA256":
			k.algorithm = sha256.New
		case "SHA512":
			k.algorithm = sha512.New
		default:
			return nil, fmt.Errorf("totp: unsupported algorithm %q", q.Get("algorithm"))
		}
	}

	secret, err := decodeBase32(encoded)
	if err != nil {
		// The error of the decoder quotes the input, which is the secret.
		return nil, errors.New("totp: the secret is not valid base32")
	}
	if len(secret) == 0 {
		return nil, errors.New("totp: the secret is empty")
	}
	k.secret = secret
	return k, nil
}

func decodeBase32(s string) ([]byte, error) {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(s))
	return base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
}

// Code returns the code for the time t.
func (k *Key) Code(t time.Time) string {
	counter := uint64(t.Unix() / int64(k.period/time.Second))
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(k.algorithm, k.secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	// Dynamic truncation, RFC 4226 section 5.3.
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff

	mod := uint32(1)
	for range k.digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", k.digits, value%mod)
}

// Remaining returns how long the code for t stays valid.
func (k *Key) Remaining(t time.Time) time.Duration {
	elapsed := time.Duration(t.UnixNano()) % k.period
	return k.period - elapsed
}
