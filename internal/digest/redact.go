package digest

import "regexp"

// addressLike is anything shaped like an email address: a local part, an
// @ and a domain, in any case, with Unicode (IDN) or punycode (xn--)
// domains, inside the quotes or brackets providers print around them.
var addressLike = regexp.MustCompile(`[\p{L}\p{N}._%+\-]+@[\p{L}\p{N}.\-\[\]:]+`)

// RedactAddresses replaces everything in s that looks like an email
// address with "[address]", so a provider's error can go to the logs and
// the digest's row without the person's address.
func RedactAddresses(s string) string {
	return addressLike.ReplaceAllString(s, "[address]")
}
