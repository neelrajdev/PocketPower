// Package auth holds the pairing-code and request-signing logic of PocketPower.
//
// Each paired phone gets a random 256-bit device key. Every request the phone
// sends is signed with HMAC-SHA256 over a small canonical string. The laptop
// checks the signature, the timestamp and a nonce before it does anything.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Protocol is the version tag that is part of every signed string.
	Protocol = "pp1"

	// MaxClockSkew is how far the phone clock may differ from the laptop clock.
	MaxClockSkew = 5 * time.Minute

	// NonceTTL is how long a used nonce is remembered to block replays.
	NonceTTL = 10 * time.Minute

	// MaxNonces caps the replay cache so it can never grow without limit.
	MaxNonces = 2048

	// PairCodeTTL is how long a one-time pairing code stays valid.
	PairCodeTTL = 5 * time.Minute

	// MaxPairAttempts is the number of wrong codes allowed before a short lock.
	MaxPairAttempts = 5

	// PairLockTime is how long pairing is locked after too many wrong codes.
	PairLockTime = 30 * time.Second
)

var (
	ErrBadRequest   = errors.New("bad request")
	ErrBadSignature = errors.New("bad signature")
	ErrStaleTime    = errors.New("stale timestamp")
	ErrReplay       = errors.New("replayed nonce")
)

// NewDeviceKey returns 32 random bytes, base64 encoded for storage.
func NewDeviceKey() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// DecodeKey turns a stored key back into raw bytes.
func DecodeKey(b64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) != 32 {
		return nil, ErrBadRequest
	}
	return raw, nil
}

// NewDeviceID returns a random 16 character hex ID.
func NewDeviceID() (string, error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// BodyHash is the hex SHA-256 of a request body.
func BodyHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Canonical builds the exact string that both apps sign.
//
//	pp1
//	<device id>
//	<unix seconds>
//	<nonce>
//	<METHOD>
//	<path>
//	<sha256 hex of body>
func Canonical(deviceID, timestamp, nonce, method, path, bodyHash string) string {
	return strings.Join([]string{
		Protocol,
		deviceID,
		timestamp,
		nonce,
		strings.ToUpper(method),
		path,
		strings.ToLower(bodyHash),
	}, "\n")
}

// Sign returns the lowercase hex HMAC-SHA256 of the canonical string.
func Sign(key []byte, canonical string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// NonceCache remembers recently used nonces. It is safe for concurrent use.
type NonceCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// NewNonceCache returns an empty cache.
func NewNonceCache() *NonceCache {
	return &NonceCache{seen: make(map[string]time.Time)}
}

// Use records a nonce. It returns ErrReplay when the nonce was seen before.
func (c *NonceCache) Use(nonce string, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = make(map[string]time.Time)
	}
	if exp, ok := c.seen[nonce]; ok && now.Before(exp) {
		return ErrReplay
	}
	for k, exp := range c.seen {
		if !now.Before(exp) {
			delete(c.seen, k)
		}
	}
	if len(c.seen) >= MaxNonces {
		return ErrReplay
	}
	c.seen[nonce] = now.Add(NonceTTL)
	return nil
}

// Verify checks a signed request. It does not trust the caller: the signature
// is checked before the nonce cache is touched.
func Verify(key []byte, deviceID, timestamp, nonce, method, path string, body []byte, sigHex string, now time.Time, nonces *NonceCache) error {
	if len(key) != 32 || deviceID == "" || len(deviceID) > 64 {
		return ErrBadRequest
	}
	if len(nonce) < 8 || len(nonce) > 64 || len(sigHex) != 64 {
		return ErrBadRequest
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrBadRequest
	}
	diff := now.Sub(time.Unix(ts, 0))
	if diff > MaxClockSkew || diff < -MaxClockSkew {
		return ErrStaleTime
	}
	canon := Canonical(deviceID, timestamp, strings.ToLower(nonce), method, path, BodyHash(body))
	want := Sign(key, canon)
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(sigHex))) {
		return ErrBadSignature
	}
	if nonces != nil {
		if err := nonces.Use(strings.ToLower(nonce), now); err != nil {
			return err
		}
	}
	return nil
}

// NewNonce returns 16 random bytes as hex, for use as a request nonce.
func NewNonce() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// Pairing holds the one-time pairing code shown in the tray app.
type Pairing struct {
	mu          sync.Mutex
	ttl         time.Duration
	code        string
	expires     time.Time
	fails       int
	lockedUntil time.Time
}

// NewPairing creates a pairing state with a fresh code.
func NewPairing(now time.Time, ttl time.Duration) *Pairing {
	if ttl <= 0 {
		ttl = PairCodeTTL
	}
	p := &Pairing{ttl: ttl}
	p.code, p.expires = newPairCode(now, ttl)
	return p
}

func newPairCode(now time.Time, ttl time.Duration) (string, time.Time) {
	// Rejection sampling keeps the code uniform over 000000..999999.
	var buf [4]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			panic("crypto/rand failed: " + err.Error())
		}
		n := int(buf[0])<<24 | int(buf[1])<<16 | int(buf[2])<<8 | int(buf[3])
		limit := (1 << 32) - ((1 << 32) % 1000000)
		if n < limit {
			return fmt.Sprintf("%06d", n%1000000), now.Add(ttl)
		}
	}
}

// Current returns the active code and its expiry. An expired code is replaced.
func (p *Pairing) Current(now time.Time) (string, time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !now.Before(p.expires) {
		p.code, p.expires = newPairCode(now, p.ttl)
	}
	return p.code, p.expires
}

// Refresh replaces the code with a new one right away.
func (p *Pairing) Refresh(now time.Time) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.code, p.expires = newPairCode(now, p.ttl)
	p.fails = 0
	return p.code
}

// Redeem checks a code. A correct code is used up and replaced at once.
// Wrong codes are rate limited.
func (p *Pairing) Redeem(input string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if now.Before(p.lockedUntil) {
		return false
	}
	if !now.Before(p.expires) {
		p.code, p.expires = newPairCode(now, p.ttl)
		p.fails = 0
		return false
	}
	input = strings.TrimSpace(input)
	if len(input) != 6 || subtle.ConstantTimeCompare([]byte(input), []byte(p.code)) != 1 {
		p.fails++
		if p.fails >= MaxPairAttempts {
			p.fails = 0
			p.lockedUntil = now.Add(PairLockTime)
		}
		return false
	}
	p.fails = 0
	p.code, p.expires = newPairCode(now, p.ttl)
	return true
}
