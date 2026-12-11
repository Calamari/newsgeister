package digest

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"time"
)

// The links in a digest carry what they are about and a signature, so
// nothing is stored for them. Each kind has a key of its own, derived from
// the email key (EMAIL_HMAC_KEY) as the invite opt-out's is, so a signature
// of one kind is never valid as another, or as an address HMAC.
const (
	linkInfo        = "newsgeister digest link"
	unsubscribeInfo = "newsgeister digest unsubscribe"
	signatureSize   = 16
)

// Keys are the digest links' signing keys.
type Keys struct {
	link, unsubscribe []byte
}

// KeysFrom derives the digest links' keys from the email key.
func KeysFrom(emailKey []byte) Keys {
	return Keys{link: derive(emailKey, linkInfo), unsubscribe: derive(emailKey, unsubscribeInfo)}
}

func derive(secret []byte, info string) []byte {
	key, err := hkdf.Key(sha256.New, secret, nil, info, sha256.Size)
	if err != nil {
		// Only for a length hkdf can't make; sha256.Size always fits.
		panic(err)
	}

	return key
}

// Link is a story link of a digest: it records an open of ItemID for
// UserID until Expires.
type Link struct {
	UserID  int64
	ItemID  int64
	Expires time.Time
}

// Token is the link's part of the URL.
func (k Keys) Token(l Link) string {
	payload := binary.AppendUvarint(nil, uint64(l.UserID))
	payload = binary.AppendUvarint(payload, uint64(l.ItemID))
	payload = binary.AppendUvarint(payload, uint64(l.Expires.Unix()))

	return seal(k.link, payload)
}

// ParseToken reads a link's token. ok is false for a token that wasn't
// signed with the key (forged or altered); an expired link still parses,
// and the caller checks Expires.
func (k Keys) ParseToken(token string) (Link, bool) {
	payload, ok := open(k.link, token)
	if !ok {
		return Link{}, false
	}
	var values [3]uint64
	for i := range values {
		v, n := binary.Uvarint(payload)
		if n <= 0 {
			return Link{}, false
		}
		values[i], payload = v, payload[n:]
	}
	if len(payload) != 0 || values[0] == 0 || values[1] == 0 || values[0] > 1<<62 || values[1] > 1<<62 || values[2] > 1<<40 {
		return Link{}, false
	}

	return Link{UserID: int64(values[0]), ItemID: int64(values[1]), Expires: time.Unix(int64(values[2]), 0).UTC()}, true
}

// UnsubscribeCode is the part of a person's unsubscribe link that names
// them. It doesn't expire: an old digest's footer keeps working.
func (k Keys) UnsubscribeCode(userID int64) string {
	return seal(k.unsubscribe, binary.AppendUvarint(nil, uint64(userID)))
}

// ParseUnsubscribeCode returns the person an unsubscribe code names.
func (k Keys) ParseUnsubscribeCode(code string) (int64, bool) {
	payload, ok := open(k.unsubscribe, code)
	if !ok {
		return 0, false
	}
	v, n := binary.Uvarint(payload)
	if n <= 0 || n != len(payload) || v == 0 || v > 1<<62 {
		return 0, false
	}

	return int64(v), true
}

func seal(key, payload []byte) string {
	enc := base64.RawURLEncoding

	return enc.EncodeToString(payload) + "." + enc.EncodeToString(sign(key, payload))
}

func open(key []byte, s string) ([]byte, bool) {
	// One spelling per token: only the URL alphabet and the one dot get
	// through (Go's decoder would skip line breaks), and Strict refuses a
	// last character altered in its unused bits.
	enc := base64.RawURLEncoding.Strict()
	if len(s) > 200 || !urlSafe(s) {
		return nil, false
	}
	data, sig, ok := strings.Cut(s, ".")
	if !ok {
		return nil, false
	}
	payload, err1 := enc.DecodeString(data)
	given, err2 := enc.DecodeString(sig)
	if err1 != nil || err2 != nil || len(given) != signatureSize {
		return nil, false
	}

	return payload, subtle.ConstantTimeCompare(given, sign(key, payload)) == 1
}

// urlSafe reports whether s has only the characters of base64's URL
// alphabet and dots.
func urlSafe(s string) bool {
	for i := range len(s) {
		c := s[i]
		if !('A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}

	return true
}

func sign(key, payload []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(payload)

	return m.Sum(nil)[:signatureSize]
}
