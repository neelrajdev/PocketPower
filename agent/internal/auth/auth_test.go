package auth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// sharedKey is bytes 0x00..0x1f. The Android app uses the same key and the
// same expected signature in its unit test, so both sides must agree.
func sharedKey(t *testing.T) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSignTestVector(t *testing.T) {
	key := sharedKey(t)
	body := []byte(`{"action":"sleep"}`)
	if got := BodyHash(body); got != "2d4b321655a503fd04f7fd41583a2c9f63f61b55a44522805038fab52ab6a56b" {
		t.Fatalf("body hash = %s", got)
	}
	canon := Canonical("dev_test", "1700000000", "a1b2c3d4e5f60718", "POST", "/v1/command", BodyHash(body))
	want := "ba57c38fde37d59723efc73d9286816bf2fae407f97da9cfb0064ef0bf919f71"
	// The Android unit test uses the same key, canonical string and signature.
	if got := Sign(key, canon); got != want {
		t.Fatalf("signature = %s, want %s", got, want)
	}
}

func TestVerifyAcceptsValidRequest(t *testing.T) {
	key := sharedKey(t)
	now := time.Unix(1700000000, 0)
	body := []byte(`{"action":"restart"}`)
	nonce := "a1b2c3d4e5f60718"
	canon := Canonical("dev_1", "1700000000", nonce, "post", "/v1/command", BodyHash(body))
	sig := Sign(key, canon)
	// Upper-case method and signature must be accepted too.
	if err := Verify(key, "dev_1", "1700000000", nonce, "POST", "/v1/command", body, strings.ToUpper(sig), now, NewNonceCache()); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
}

func TestVerifyRejectsBadRequests(t *testing.T) {
	key := sharedKey(t)
	now := time.Unix(1700000000, 0)
	body := []byte(`{"action":"shutdown"}`)
	nonce := "0123456789abcdef"
	ts := "1700000000"
	sign := func(b []byte) string {
		return Sign(key, Canonical("dev_1", ts, nonce, "POST", "/v1/command", BodyHash(b)))
	}

	cases := []struct {
		name string
		run  func(nonces *NonceCache) error
		want error
	}{
		{
			name: "wrong key",
			run: func(n *NonceCache) error {
				other := make([]byte, 32)
				return Verify(other, "dev_1", ts, nonce, "POST", "/v1/command", body, sign(body), now, n)
			},
			want: ErrBadSignature,
		},
		{
			name: "tampered body",
			run: func(n *NonceCache) error {
				return Verify(key, "dev_1", ts, nonce, "POST", "/v1/command", []byte(`{"action":"sleep"}`), sign(body), now, n)
			},
			want: ErrBadSignature,
		},
		{
			name: "wrong path",
			run: func(n *NonceCache) error {
				return Verify(key, "dev_1", ts, nonce, "POST", "/v1/clipboard", body, sign(body), now, n)
			},
			want: ErrBadSignature,
		},
		{
			name: "wrong device id",
			run: func(n *NonceCache) error {
				return Verify(key, "dev_2", ts, nonce, "POST", "/v1/command", body, sign(body), now, n)
			},
			want: ErrBadSignature,
		},
		{
			name: "too old",
			run: func(n *NonceCache) error {
				return Verify(key, "dev_1", ts, nonce, "POST", "/v1/command", body, sign(body), now.Add(MaxClockSkew+time.Second), n)
			},
			want: ErrStaleTime,
		},
		{
			name: "too far in the future",
			run: func(n *NonceCache) error {
				return Verify(key, "dev_1", ts, nonce, "POST", "/v1/command", body, sign(body), now.Add(-MaxClockSkew-time.Second), n)
			},
			want: ErrStaleTime,
		},
		{
			name: "short nonce",
			run: func(n *NonceCache) error {
				return Verify(key, "dev_1", ts, "abc", "POST", "/v1/command", body, sign(body), now, n)
			},
			want: ErrBadRequest,
		},
		{
			name: "bad timestamp",
			run: func(n *NonceCache) error {
				return Verify(key, "dev_1", "soon", nonce, "POST", "/v1/command", body, sign(body), now, n)
			},
			want: ErrBadRequest,
		},
		{
			name: "wrong key size",
			run: func(n *NonceCache) error {
				return Verify(key[:16], "dev_1", ts, nonce, "POST", "/v1/command", body, sign(body), now, n)
			},
			want: ErrBadRequest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(NewNonceCache()); err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestVerifyBlocksReplay(t *testing.T) {
	key := sharedKey(t)
	now := time.Unix(1700000000, 0)
	body := []byte(`{"action":"sleep"}`)
	nonce := "0123456789abcdef"
	canon := Canonical("dev_1", "1700000000", nonce, "POST", "/v1/command", BodyHash(body))
	sig := Sign(key, canon)
	cache := NewNonceCache()
	if err := Verify(key, "dev_1", "1700000000", nonce, "POST", "/v1/command", body, sig, now, cache); err != nil {
		t.Fatalf("first request rejected: %v", err)
	}
	if err := Verify(key, "dev_1", "1700000000", nonce, "POST", "/v1/command", body, sig, now.Add(time.Second), cache); err != ErrReplay {
		t.Fatalf("replay not blocked: %v", err)
	}
	// A fresh nonce works again.
	canon2 := Canonical("dev_1", "1700000001", "fedcba0987654321", "POST", "/v1/command", BodyHash(body))
	if err := Verify(key, "dev_1", "1700000001", "fedcba0987654321", "POST", "/v1/command", body, Sign(key, canon2), now, cache); err != nil {
		t.Fatalf("second valid request rejected: %v", err)
	}
}

func TestPairingCodeIsOneTime(t *testing.T) {
	now := time.Unix(1700000000, 0)
	p := NewPairing(now, PairCodeTTL)
	code, _ := p.Current(now)
	if len(code) != 6 {
		t.Fatalf("code %q is not 6 digits", code)
	}
	if !p.Redeem(code, now.Add(time.Minute)) {
		t.Fatal("correct code rejected")
	}
	next, _ := p.Current(now.Add(time.Minute))
	if next == code {
		t.Fatal("used code was not replaced")
	}
	if p.Redeem(code, now.Add(time.Minute)) {
		t.Fatal("used code accepted twice")
	}
}

func TestPairingCodeExpires(t *testing.T) {
	now := time.Unix(1700000000, 0)
	p := NewPairing(now, PairCodeTTL)
	code, _ := p.Current(now)
	if p.Redeem(code, now.Add(PairCodeTTL)) {
		t.Fatal("expired code accepted")
	}
	fresh, _ := p.Current(now.Add(PairCodeTTL))
	if fresh == code {
		t.Fatal("expired code was not replaced")
	}
	if !p.Redeem(fresh, now.Add(PairCodeTTL+time.Second)) {
		t.Fatal("fresh code rejected")
	}
}

func TestPairingCodeRateLimit(t *testing.T) {
	now := time.Unix(1700000000, 0)
	p := NewPairing(now, PairCodeTTL)
	code, _ := p.Current(now)
	for i := 0; i < MaxPairAttempts; i++ {
		if p.Redeem("000000", now) && code != "000000" {
			t.Fatal("wrong code accepted")
		}
	}
	// Now locked: even the correct code is refused for a while.
	if p.Redeem(code, now.Add(time.Second)) {
		t.Fatal("pairing was not locked after too many wrong codes")
	}
	if !p.Redeem(code, now.Add(PairLockTime+time.Second)) {
		t.Fatal("pairing did not unlock after the lock time")
	}
}

func TestDeviceKeyAndID(t *testing.T) {
	k1, err := NewDeviceKey()
	if err != nil {
		t.Fatal(err)
	}
	k2, _ := NewDeviceKey()
	if k1 == k2 {
		t.Fatal("two device keys are equal")
	}
	raw, err := DecodeKey(k1)
	if err != nil || len(raw) != 32 {
		t.Fatalf("stored key does not decode to 32 bytes: %v", err)
	}
	if _, err := DecodeKey("short"); err == nil {
		t.Fatal("bad key accepted")
	}
	id, err := NewDeviceID()
	if err != nil || len(id) != 16 {
		t.Fatalf("bad device id %q: %v", id, err)
	}
	nonce, err := NewNonce()
	if err != nil || len(nonce) != 32 {
		t.Fatalf("bad nonce %q: %v", nonce, err)
	}
}
