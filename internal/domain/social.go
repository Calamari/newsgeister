package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"strings"
	"unicode/utf8"
)

// Limits on recommendations, comments and invites (architecture §8).
const (
	// NoteMaxLength and CommentMaxLength count characters, not bytes.
	NoteMaxLength    = 500
	CommentMaxLength = 1000
	// MaxEmailRecipients is how many addresses one recommendation may go to.
	MaxEmailRecipients = 5
	// MaxOpenInviteLinks is how many unused copied invite links a person may
	// hold at once.
	MaxOpenInviteLinks = 20
	// HandleSearchMin and HandleSearchMax bound the handle search: the
	// shortest prefix it answers and the most results it gives.
	HandleSearchMin = 2
	HandleSearchMax = 20
)

// NormalizeEmail is how an address is compared and hashed: trimmed and in
// lowercase, without provider-specific rewriting (dots and "+tags" stay).
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// EmailHMAC is the keyed hash of a normalized address that stands in for it
// wherever an address would otherwise be stored (invites, opt-outs, account
// matching). A plain hash would not do: addresses are guessable.
func EmailHMAC(key []byte, email string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(NormalizeEmail(email)))

	return mac.Sum(nil)
}

// CleanUserText makes a note or comment plain text: control characters out
// (newlines kept), surrounding space trimmed, runs of more than two line
// breaks shortened. It reports false when the text is longer than max
// characters afterwards.
func CleanUserText(text string, max int) (string, bool) {
	var b strings.Builder
	breaks := 0
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch {
		case r == '\n':
			breaks++
			if breaks > 2 {
				continue
			}
		case r == '\t':
			r = ' '
			breaks = 0
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == utf8.RuneError:
			continue
		default:
			breaks = 0
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())

	return cleaned, utf8.RuneCountInString(cleaned) <= max
}
