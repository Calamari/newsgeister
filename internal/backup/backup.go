// Package backup names the database backups and decides which to keep:
// the newest of each of the last Daily days, Weekly ISO weeks and Monthly
// months that have one (grandfather-father-son). It also encrypts and
// decrypts a stream with age.
package backup

import (
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
)

// Prefix is the folder the backups live in on their disk.
const Prefix = "postgres"

// stamp is the time in an object's name, UTC.
const stamp = "20060102T150405Z"

// Name is the object a backup taken at t is stored as:
// postgres/2026/12/11/newsgeister-20261211T031700Z.dump.age.
func Name(t time.Time) string {
	t = t.UTC()

	return path.Join(Prefix, t.Format("2006/01/02"), "newsgeister-"+t.Format(stamp)+".dump.age")
}

// Parse reads the time out of an object's name; ok is false for anything
// that isn't a backup.
func Parse(name string) (time.Time, bool) {
	base := path.Base(name)
	if !strings.HasPrefix(base, "newsgeister-") || !strings.HasSuffix(base, ".dump.age") {
		return time.Time{}, false
	}
	t, err := time.Parse(stamp, strings.TrimSuffix(strings.TrimPrefix(base, "newsgeister-"), ".dump.age"))

	return t, err == nil
}

// Keep is how many daily, weekly and monthly backups stay.
type Keep struct {
	Daily, Weekly, Monthly int
}

// Default keeps 7 daily, 4 weekly and 6 monthly backups.
var Default = Keep{Daily: 7, Weekly: 4, Monthly: 6}

// Longest is how long the oldest backup Keep holds can be: a monthly one
// is kept for Monthly months after the month it was taken in.
func (k Keep) Longest() time.Duration {
	return time.Duration(k.Monthly+1) * 31 * 24 * time.Hour
}

// Expired lists the backups (object names) that Keep no longer holds.
// Names that aren't backups are left alone. The newest backup is always
// kept.
func (k Keep) Expired(names []string) []string {
	type b struct {
		name string
		at   time.Time
	}
	var all []b
	for _, n := range names {
		if t, ok := Parse(n); ok {
			all = append(all, b{n, t})
		}
	}
	slices.SortFunc(all, func(x, y b) int { return y.at.Compare(x.at) })

	keep := map[string]bool{}
	pick := func(limit int, period func(time.Time) string) {
		seen := map[string]bool{}
		for _, x := range all {
			p := period(x.at)
			if seen[p] {
				continue
			}
			if len(seen) == limit {
				return
			}
			seen[p] = true
			keep[x.name] = true
		}
	}
	pick(k.Daily, func(t time.Time) string { return t.Format(time.DateOnly) })
	pick(k.Weekly, func(t time.Time) string { y, w := t.ISOWeek(); return fmt.Sprint(y, "-", w) })
	pick(k.Monthly, func(t time.Time) string { return t.Format("2006-01") })
	if len(all) > 0 {
		keep[all[0].name] = true
	}

	var expired []string
	for _, x := range all {
		if !keep[x.name] {
			expired = append(expired, x.name)
		}
	}

	return expired
}

// ParseRecipients reads age public keys, one or more, separated by commas
// or white space: X25519 ones (age1…) or post-quantum hybrid ones
// (age1pq1…, what age-keygen makes since age 1.3). age encrypts to hybrid
// keys only together with other hybrid keys, so all must be of one kind.
func ParseRecipients(s string) ([]age.Recipient, error) {
	var recipients []age.Recipient
	hybrid := 0
	for _, field := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
		var r age.Recipient
		var err error
		if strings.HasPrefix(field, "age1pq1") {
			r, err = age.ParseHybridRecipient(field)
			hybrid++
		} else {
			r, err = age.ParseX25519Recipient(field)
		}
		if err != nil {
			// age's error quotes the whole value, which may be a secret key.
			return nil, fmt.Errorf("backup: %q isn't an age public key (age1…)", short(field))
		}
		recipients = append(recipients, r)
	}
	if hybrid > 0 && hybrid < len(recipients) {
		return nil, fmt.Errorf("backup: the keys mix post-quantum (age1pq1…) and classic (age1…) ones; make them all of one kind")
	}

	return recipients, nil
}

// Encrypt returns a writer that encrypts to the recipients into w; close
// it to finish the file.
func Encrypt(w io.Writer, recipients ...age.Recipient) (io.WriteCloser, error) {
	if len(recipients) == 0 {
		return nil, fmt.Errorf("backup: no recipient to encrypt to")
	}

	return age.Encrypt(w, recipients...)
}

// Decrypt reads an encrypted backup with the identities of an age key file
// (as age-keygen writes it).
func Decrypt(r io.Reader, keyFile io.Reader) (io.Reader, error) {
	identities, err := age.ParseIdentities(keyFile)
	if err != nil {
		return nil, fmt.Errorf("backup: the key file: %w", err)
	}

	return age.Decrypt(r, identities...)
}

// CheckKey reports whether the key file holds the secret key of one of
// the recipients, so the restore test can read what the backups write.
func CheckKey(keyFile io.Reader, recipients []age.Recipient) error {
	identities, err := age.ParseIdentities(keyFile)
	if err != nil {
		return fmt.Errorf("backup: the key file: %w", err)
	}
	for _, id := range identities {
		var public string
		switch id := id.(type) {
		case *age.X25519Identity:
			public = id.Recipient().String()
		case *age.HybridIdentity:
			public = id.Recipient().String()
		default:
			continue
		}
		for _, r := range recipients {
			if s, ok := r.(fmt.Stringer); ok && s.String() == public {
				return nil
			}
		}
	}

	return fmt.Errorf("backup: the key file holds none of the recipients' secret keys")
}

// short is the start of a value, enough to recognise it in an error
// without printing a whole key.
func short(s string) string {
	if len(s) > 12 {
		return s[:12] + "…"
	}

	return s
}
