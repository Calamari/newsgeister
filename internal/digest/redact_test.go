package digest

import "testing"

func TestRedactAddressesTakesEveryAddressShape(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"550 mailbox ana@example.com unavailable", "550 mailbox [address] unavailable"},
		{"550 <Ana.Berg@Example.COM>: no such user", "550 <[address]>: no such user"},
		{`invalid "to": ana+digest@münchen.de`, `invalid "to": [address]`},
		{"to=ana@xn--mnchen-3ya.de, cc=bob@example.org", "to=[address], cc=[address]"},
		{"jörg@bücher.example rejected", "[address] rejected"},
		{"421 try again later", "421 try again later"},
	} {
		if got := RedactAddresses(tc.in); got != tc.want {
			t.Errorf("RedactAddresses(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
