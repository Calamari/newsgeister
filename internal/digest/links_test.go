package digest

import (
	"strings"
	"testing"
	"time"
)

func TestAStoryLinkCarriesItsPersonItemAndExpiry(t *testing.T) {
	keys := KeysFrom([]byte("an email key"))
	link := Link{UserID: 42, ItemID: 9001, Expires: utc("2027-06-15T05:00:00Z")}
	token := keys.Token(link)

	got, ok := keys.ParseToken(token)
	if !ok || got != link {
		t.Fatalf("parsed %+v, %v", got, ok)
	}
	if len(token) > 60 {
		t.Errorf("token %q is long", token)
	}

	// Another person or item can't be put in without the key.
	forged := keys.Token(Link{UserID: 43, ItemID: 9001, Expires: link.Expires})
	data, _, _ := strings.Cut(forged, ".")
	_, sig, _ := strings.Cut(token, ".")
	for _, bad := range []string{
		data + "." + sig, token + "x", "x" + token, "", ".", token[:len(token)-1],
		KeysFrom([]byte("another key")).Token(link),
	} {
		if _, ok := keys.ParseToken(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestEachLinkKindHasAKeyOfItsOwn(t *testing.T) {
	keys := KeysFrom([]byte("an email key"))
	// The same payload bytes signed for one kind don't pass as the other.
	code := keys.UnsubscribeCode(42)
	if _, ok := keys.ParseToken(code); ok {
		t.Error("an unsubscribe code passed as a story link")
	}
	token := keys.Token(Link{UserID: 42, ItemID: 1, Expires: time.Unix(1, 0)})
	if _, ok := keys.ParseUnsubscribeCode(token); ok {
		t.Error("a story link passed as an unsubscribe code")
	}
	if string(keys.link) == string(keys.unsubscribe) || string(keys.link) == "an email key" {
		t.Error("the keys aren't derived apart")
	}
}

func TestAnUnsubscribeCodeNamesOnePerson(t *testing.T) {
	keys := KeysFrom([]byte("an email key"))
	code := keys.UnsubscribeCode(7)
	if id, ok := keys.ParseUnsubscribeCode(code); !ok || id != 7 {
		t.Fatalf("parsed %d, %v", id, ok)
	}
	other := keys.UnsubscribeCode(8)
	data, _, _ := strings.Cut(other, ".")
	_, sig, _ := strings.Cut(code, ".")
	if _, ok := keys.ParseUnsubscribeCode(data + "." + sig); ok {
		t.Error("a swapped person passed")
	}
}

// The last character of a 16-byte signature carries four unused bits; a
// token that differs only there is another token, and refused.
func TestATokenHasOneSpelling(t *testing.T) {
	keys := KeysFrom([]byte("0123456789abcdef0123456789abcdef"))
	token := keys.Token(Link{UserID: 2, ItemID: 1784, Expires: time.Unix(1_800_000_000, 0)})
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	last := strings.IndexByte(alphabet, token[len(token)-1])
	for bit := range 4 {
		altered := token[:len(token)-1] + string(alphabet[last^(1<<bit)])
		if _, ok := keys.ParseToken(altered); ok {
			t.Errorf("%q, altered in an unused bit, was accepted", altered)
		}
	}
	if _, ok := keys.ParseToken(token); !ok {
		t.Error("the token itself was refused")
	}
}

// Go's base64 decoder skips \r and \n even when strict: a token or code
// with a line break inserted is a second spelling and must not count.
func TestTokensRefuseLineBreaksAndForeignCharacters(t *testing.T) {
	keys := KeysFrom([]byte("0123456789abcdef0123456789abcdef"))
	token := keys.Token(Link{UserID: 42, ItemID: 7, Expires: time.Unix(1_900_000_000, 0)})
	code := keys.UnsubscribeCode(42)
	for _, insert := range []string{"\n", "\r\n", "\r", " ", "=", "+", "/"} {
		if l, ok := keys.ParseToken(token[:2] + insert + token[2:]); ok {
			t.Errorf("a token with %q inserted parses: %+v", insert, l)
		}
		if _, ok := keys.ParseUnsubscribeCode(code[:1] + insert + code[1:]); ok {
			t.Errorf("an unsubscribe code with %q inserted parses", insert)
		}
	}
	if _, ok := keys.ParseToken(token); !ok {
		t.Error("the token itself was refused")
	}
	if _, ok := keys.ParseUnsubscribeCode(code); !ok {
		t.Error("the code itself was refused")
	}
}
