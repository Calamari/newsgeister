package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestHandles(t *testing.T) {
	cases := map[string]error{
		"mara":                  nil,
		"night_owl_42":          nil,
		"abc":                   nil,
		strings.Repeat("a", 30): nil,
		"ab":                    ErrHandleLength,
		strings.Repeat("a", 31): ErrHandleLength,
		"dash-ed":               ErrHandleChars,
		"ümlaut":                ErrHandleChars,
		"admin":                 ErrHandleReserved,
		"newsgeister":           ErrHandleReserved,
		"admin_team":            ErrHandleReserved,
		"reader_admin":          nil,
	}
	for handle, want := range cases {
		if got := CheckHandle(handle); !errors.Is(got, want) {
			t.Errorf("CheckHandle(%q) = %v, want %v", handle, got, want)
		}
	}
}

func TestNormalizeHandle(t *testing.T) {
	if got := NormalizeHandle("  @Night_Owl "); got != "night_owl" {
		t.Errorf("NormalizeHandle = %q", got)
	}
}
