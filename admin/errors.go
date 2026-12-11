package admin

import (
	"strings"

	"app/internal/digest"
)

// ErrorLine is what the admin pages show of an error: its first line, at
// most 500 bytes, with anything shaped like an email address redacted.
// Errors of jobs and tasks can quote a provider's answer, which can name
// the person's address.
func ErrorLine(message string) string {
	message, _, _ = strings.Cut(message, "\n")
	if len(message) > 500 {
		message = strings.ToValidUTF8(message[:500], "")
	}

	return digest.RedactAddresses(strings.TrimSpace(message))
}
