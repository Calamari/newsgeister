package backup

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"app/internal/domain"
)

func TestNamesRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 11, 3, 17, 5, 0, time.FixedZone("CET", 3600))
	name := Name(at)
	if name != "postgres/2026/12/11/newsgeister-20261211T021705Z.dump.age" {
		t.Fatalf("Name = %s", name)
	}
	if got, ok := Parse(name); !ok || !got.Equal(at) {
		t.Errorf("Parse = %v, %v", got, ok)
	}
	for _, other := range []string{"postgres/2026/12/11/notes.txt", "newsgeister-x.dump.age", ""} {
		if _, ok := Parse(other); ok {
			t.Errorf("Parse(%q) ok", other)
		}
	}
}

func TestKeepHoldsSevenDailyFourWeeklySixMonthly(t *testing.T) {
	now := time.Date(2026, 12, 11, 3, 17, 0, 0, time.UTC)
	var names []string
	// A year of nightly backups, and a second one on some days.
	for d := range 365 {
		at := now.AddDate(0, 0, -d)
		names = append(names, Name(at))
		if d%10 == 0 {
			names = append(names, Name(at.Add(-time.Hour)))
		}
	}
	names = append(names, "postgres/README", Name(now.AddDate(0, 0, -100))+".2")
	expired := Default.Expired(names, now)
	var kept []time.Time
	for _, n := range names {
		if slices.Contains(expired, n) {
			continue
		}
		if at, ok := Parse(n); ok {
			kept = append(kept, at)
		}
	}
	if slices.Contains(expired, "postgres/README") {
		t.Error("a file that isn't a backup was expired")
	}
	if !slices.Contains(expired, Name(now.AddDate(0, 0, -100))+".2") {
		t.Error("an expired backup's second piece stayed")
	}
	if len(kept) > 17 || len(kept) < 13 {
		t.Errorf("kept %d backups, want 13 to 17: %v", len(kept), kept)
	}
	slices.SortFunc(kept, func(a, b time.Time) int { return b.Compare(a) })
	for i := range 7 {
		if want := now.AddDate(0, 0, -i); !kept[i].Equal(want) {
			t.Errorf("daily %d = %v, want %v", i, kept[i], want)
		}
	}
	oldest := kept[len(kept)-1]
	// The newest of each of six months, this one included: July's last day.
	if want := time.Date(2026, 7, 31, 3, 17, 0, 0, time.UTC); !oldest.Equal(want) {
		t.Errorf("the oldest kept is %v, want %v", oldest, want)
	}
	if Default.Longest() < now.Sub(oldest) {
		t.Errorf("Longest %v is shorter than the oldest kept backup's age %v", Default.Longest(), now.Sub(oldest))
	}
}

func TestOneDailyHoldsTheNewest(t *testing.T) {
	now := time.Now()
	names := []string{Name(now)}
	if got := (Keep{Daily: 1}).Expired(names, now); len(got) != 0 {
		t.Errorf("expired %v", got)
	}
}

// Every slot counts towards how long a backup can stay: 52 weekly or 365
// daily ones keep a year, whatever the monthly ones say.
func TestLongestCountsEverySlot(t *testing.T) {
	day := 24 * time.Hour
	for _, c := range []struct {
		keep Keep
		want time.Duration
	}{
		{Default, 217 * day},
		{Keep{Daily: 365}, 365 * day},
		{Keep{Daily: 7, Weekly: 52}, 53 * 7 * day},
		{Keep{Daily: 7, Weekly: 4, Monthly: 0}, 35 * day},
	} {
		if got := c.keep.Longest(); got != c.want {
			t.Errorf("%+v: Longest = %v days, want %v", c.keep, got/day, c.want/day)
		}
		now := time.Date(2026, 12, 11, 2, 47, 0, 0, time.UTC)
		var names []string
		for d := range 400 {
			names = append(names, Name(now.AddDate(0, 0, -d)))
		}
		if age := oldestKept(names, c.keep.Expired(names, now), now); age > c.keep.Longest() {
			t.Errorf("%+v keeps a backup %v days old, longer than its Longest", c.keep, age/day)
		}
	}
}

// After a gap in the backups, "the last six months that have one" would
// reach back further than the policy: those go anyway.
func TestARotationAfterAGapKeepsNothingOlderThanThePolicy(t *testing.T) {
	now := time.Date(2026, 12, 11, 2, 47, 0, 0, time.UTC)
	var names []string
	for d := time.Date(2026, 1, 1, 2, 47, 0, 0, time.UTC); d.Before(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		names = append(names, Name(d))
	}
	for d := time.Date(2026, 12, 1, 2, 47, 0, 0, time.UTC); !d.After(now); d = d.AddDate(0, 0, 1) {
		names = append(names, Name(d))
	}
	if age := oldestKept(names, Default.Expired(names, now), now); age > Default.Longest() {
		t.Errorf("after a gap the rotation keeps a backup %v days old (policy %v)", age/(24*time.Hour), Default.Longest()/(24*time.Hour))
	}
}

func oldestKept(names, expired []string, now time.Time) time.Duration {
	oldest := now
	for _, n := range names {
		if at, ok := Parse(n); ok && !slices.Contains(expired, n) && at.Before(oldest) {
			oldest = at
		}
	}

	return now.Sub(oldest)
}

func TestPieces(t *testing.T) {
	name := Name(time.Date(2026, 12, 11, 2, 47, 0, 0, time.UTC))
	if Piece(name, 1) != name || Piece(name, 3) != name+".3" {
		t.Errorf("Piece: %s, %s", Piece(name, 1), Piece(name, 3))
	}
	if _, ok := Parse(name + ".2"); ok {
		t.Error("a second piece passed for a backup of its own")
	}
	got := Pieces(name, []string{name, name + ".3", name + ".2", name + ".5"})
	if !slices.Equal(got, []string{name + ".2", name + ".3"}) {
		t.Errorf("Pieces = %v", got)
	}
}

func TestEncryptDecrypt(t *testing.T) {
	// A throwaway key, made for this test only.
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	recipients, err := ParseRecipients(id.Recipient().String() + ", ")
	if err != nil || len(recipients) != 1 {
		t.Fatalf("ParseRecipients: %v, %d", err, len(recipients))
	}
	var sealed bytes.Buffer
	w, err := Encrypt(&sealed, recipients...)
	if err != nil {
		t.Fatal(err)
	}
	plain := strings.Repeat("PGDMP database bytes ", 1000)
	if _, err := io.WriteString(w, plain); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed.Bytes(), []byte("PGDMP")) {
		t.Fatal("the encrypted file contains the plain text")
	}
	r, err := Decrypt(bytes.NewReader(sealed.Bytes()), strings.NewReader("# created: now\n"+id.String()+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err != nil || string(got) != plain {
		t.Fatalf("decrypted %d bytes, %v", len(got), err)
	}

	other, _ := age.GenerateX25519Identity()
	if _, err := Decrypt(bytes.NewReader(sealed.Bytes()), strings.NewReader(other.String())); err == nil {
		t.Error("another key decrypted it")
	}
	if _, err := ParseRecipients(id.String()); err == nil || strings.Contains(err.Error(), id.String()) {
		t.Errorf("a secret key as recipient: %v", err)
	}
}

// The privacy policy quotes domain.RetainBackups; the default rotation
// must not keep a backup longer.
func TestTheDefaultRotationKeepsNoLongerThanThePolicySays(t *testing.T) {
	if Default.Longest() > domain.RetainBackups {
		t.Errorf("the default rotation keeps backups up to %s, the policy says %s", Default.Longest(), domain.RetainBackups)
	}
}

// age-keygen makes post-quantum hybrid keys; they work as the classic
// ones do, but not mixed with them.
func TestHybridKeysRoundTrip(t *testing.T) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	recipients, err := ParseRecipients(id.Recipient().String())
	if err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	w, err := Encrypt(&sealed, recipients...)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "dump")
	w.Close()
	plain, err := Decrypt(&sealed, strings.NewReader(id.String()+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(plain); string(got) != "dump" {
		t.Errorf("decrypted %q", got)
	}
	if err := CheckKey(strings.NewReader(id.String()+"\n"), recipients); err != nil {
		t.Errorf("CheckKey: %v", err)
	}
	classic, _ := age.GenerateX25519Identity()
	if _, err := ParseRecipients(id.Recipient().String() + "," + classic.Recipient().String()); err == nil {
		t.Error("mixed kinds of keys were taken")
	}
	if err := CheckKey(strings.NewReader(classic.String()+"\n"), recipients); err == nil {
		t.Error("another key was taken for the restore test's")
	}
}
