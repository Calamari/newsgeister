package admin

import (
	"strings"

	"app/internal/redact"
)

// ErrorLine is what the admin pages show of an error: its first line, at
// most 500 bytes, redacted (redact.Text). Errors of jobs and tasks can
// quote a provider's answer, which can name the person's address, or a
// URL with a signature or a token in its query.
func ErrorLine(message string) string {
	message, _, _ = strings.Cut(message, "\n")
	if len(message) > 500 {
		message = strings.ToValidUTF8(message[:500], "")
	}

	return redact.Text(strings.TrimSpace(message))
}
