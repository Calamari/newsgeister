package domain_test

import (
	"bytes"
	"strings"
	"testing"

	"app/internal/domain"
)

func TestEmailHMACNormalizesOnlyCaseAndSpace(t *testing.T) {
	key := []byte("key")
	a := domain.EmailHMAC(key, "  Mara@Example.org ")
	if !bytes.Equal(a, domain.EmailHMAC(key, "mara@example.org")) {
		t.Error("case and surrounding space must not change the hash")
	}
	if bytes.Equal(a, domain.EmailHMAC(key, "m.ara@example.org")) {
		t.Error("dots are part of the address")
	}
	if bytes.Equal(a, domain.EmailHMAC([]byte("other"), "mara@example.org")) {
		t.Error("another key must give another hash")
	}
}

func TestCleanUserText(t *testing.T) {
	got, ok := domain.CleanUserText(" Hi\x00 there\r\n\n\n\n<b>bold</b>\t", 100)
	if !ok || got != "Hi there\n\n<b>bold</b>" {
		t.Errorf("got %q, %v", got, ok)
	}
	if _, ok := domain.CleanUserText(strings.Repeat("ä", 501), domain.NoteMaxLength); ok {
		t.Error("501 characters are too many for a note")
	}
	if _, ok := domain.CleanUserText(strings.Repeat("ä", 500), domain.NoteMaxLength); !ok {
		t.Error("500 characters fit a note, counted as characters, not bytes")
	}
}

func TestPlans(t *testing.T) {
	if p, ok := domain.ParsePlan("paid"); !ok || !p.IsPaid() {
		t.Error("paid is paid")
	}
	if p, ok := domain.ParsePlan("gold"); ok || p.IsPaid() {
		t.Error("an unknown plan is not a plan, and not paid")
	}
	if domain.Plan("free").IsPaid() {
		t.Error("free is not paid")
	}
}

func TestPageNumber(t *testing.T) {
	for raw, want := range map[string]int{
		"": 1, "0": 1, "-3": 1, "abc": 1, "1.5": 1, " 2 ": 2, "7": 7, "50": 50, "51": 50,
		"922337203685477581": 50, "99999999999999999999999": 50, "-99999999999999999999999": 1,
	} {
		if got := domain.PageNumber(raw, 50); got != want {
			t.Errorf("PageNumber(%q, 50) = %d, want %d", raw, got, want)
		}
	}
}
