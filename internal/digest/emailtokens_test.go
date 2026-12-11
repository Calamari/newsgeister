package digest

import (
	"os"
	"testing"
)

func designTokens(t *testing.T) Tokens {
	t.Helper()
	data, err := os.ReadFile("../../resources/design-system/tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := ParseTokens(data)
	if err != nil {
		t.Fatal(err)
	}

	return tokens
}

// The email's text stays legible in both modes: the contrast of each text
// role on the card and the page, as the design system asks of the app.
func TestTheEmailPalettesAreLegibleInLightAndDarkMode(t *testing.T) {
	tokens := designTokens(t)
	for name, roles := range map[string]map[string]string{"light": LightRoles, "dark": DarkRoles} {
		p, err := tokens.Palette(roles)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			text, on string
			min      float64
		}{
			{"Title", "Card", 7}, {"Title", "Page", 7},
			{"Body", "Card", 7}, {"Body", "Page", 4.5},
			{"Meta", "Card", 4.5}, {"Meta", "Page", 4.5},
			{"Link", "Card", 4.5}, {"Link", "Page", 4.5},
			{"OnButton", "Button", 4.5},
		} {
			if got := Contrast(p[c.text], p[c.on]); got < c.min {
				t.Errorf("%s: %s %s on %s %s is %.2f:1, want at least %.1f:1", name, c.text, p[c.text], c.on, p[c.on], got, c.min)
			}
		}
	}
}

func TestTheEmailTypeComesFromTheTokens(t *testing.T) {
	tokens := designTokens(t)
	if body := tokens.Types["body"]; body.Size != 15 || body.Weight != 300 {
		t.Errorf("body %+v", body)
	}
	if got := tokens.FontStack(); got != "Lexend, system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif" {
		t.Errorf("font stack %q", got)
	}
	if tokens.Colors["signal-facts"] != tokens.Colors["accent"] {
		t.Error("references aren't resolved")
	}
	if _, err := ParseTokens([]byte(`{"color":{"tokens":[{"name":"a","value":"{b}"}]}}`)); err == nil {
		t.Error("a missing reference passed")
	}
}
