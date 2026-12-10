package domain

import (
	_ "embed"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Handle rules (architecture §8.1): 3–30 letters, digits or underscores,
// unique without regard to case, not a reserved word. Handles are stored and
// shown in lowercase.
const (
	HandleMinLength = 3
	HandleMaxLength = 30
	// HandleReservedFor is how long a handle stays reserved for its former
	// owner after a rename.
	HandleReservedFor = 90 * 24 * time.Hour
)

var (
	ErrHandleLength   = errors.New("A handle has 3 to 30 characters.")
	ErrHandleChars    = errors.New("A handle has only letters, digits and _.")
	ErrHandleReserved = errors.New("This handle is reserved.")
)

var handlePattern = regexp.MustCompile(`^[a-z0-9_]+$`)

//go:embed reserved_handles.txt
var reservedHandlesText string

var reservedHandles = sync.OnceValue(func() map[string]bool {
	reserved := map[string]bool{}
	for line := range strings.Lines(reservedHandlesText) {
		word := strings.TrimSpace(line)
		if word != "" && !strings.HasPrefix(word, "#") {
			reserved[strings.ToLower(word)] = true
		}
	}

	return reserved
})

// NormalizeHandle trims a handle as typed: spaces and a leading @ go, and it
// becomes lowercase.
func NormalizeHandle(handle string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
}

// CheckHandle reports why a normalized handle can't be used, leaving out
// whether someone has it already.
func CheckHandle(handle string) error {
	switch {
	case len(handle) < HandleMinLength || len(handle) > HandleMaxLength:
		return ErrHandleLength
	case !handlePattern.MatchString(handle):
		return ErrHandleChars
	case IsReservedHandle(handle):
		return ErrHandleReserved
	}

	return nil
}

// IsReservedHandle reports whether handle is on the reserved list, or
// starts with one of its words followed by an underscore ("admin_team").
func IsReservedHandle(handle string) bool {
	reserved := reservedHandles()
	if reserved[handle] {
		return true
	}
	prefix, _, found := strings.Cut(handle, "_")

	return found && reserved[prefix]
}
