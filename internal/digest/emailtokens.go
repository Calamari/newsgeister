package digest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"math"
	"strconv"
	"strings"
)

// The digest email can't use the app's CSS variables, so its colours and
// type are generated from the design system's tokens (tokens.json) into Go
// source (`go generate ./digest`). The design system has one theme, Day;
// the email's dark palette maps its roles to other Day tokens, so the email
// stays on the design system's colours in both modes.

// Roles are the colour roles of the email, in the generated struct's order.
var Roles = []string{"Page", "Card", "Line", "Title", "Body", "Meta", "Link", "Button", "OnButton", "Track", "Facts", "Hype", "AI"}

// LightRoles and DarkRoles name the token each role takes.
var (
	LightRoles = map[string]string{
		"Page": "ground", "Card": "surface", "Line": "line",
		"Title": "ink", "Body": "ink-soft", "Meta": "ink-muted",
		"Link": "accent", "Button": "accent", "OnButton": "on-accent",
		"Track": "surface-sunken", "Facts": "signal-facts", "Hype": "signal-hype", "AI": "signal-ai",
	}
	DarkRoles = map[string]string{
		"Page": "ink", "Card": "ink", "Line": "ink-soft",
		"Title": "ground", "Body": "line", "Meta": "chart-context",
		// The accent itself is too dark to read on ink; its light mint
		// tint from the cover art palette carries links and the Why? label.
		"Link": "cover-mint-near", "Button": "accent", "OnButton": "on-accent",
		"Track": "ink-soft", "Facts": "cover-mint-far", "Hype": "signal-hype", "AI": "cover-lilac-far",
	}
)

// TypeStyles are the design system's type styles the email uses.
var TypeStyles = []string{"wordmark", "title-section", "tile-title-md", "body", "body-strong", "button", "meta", "caption"}

// Radii are the design system's radii the email uses.
var Radii = []string{"radius-bar", "radius-lg", "radius-xl"}

// fallbackFonts follow the design system's family: the email needs no web
// font, and readers without Lexend get their system's sans serif.
const fallbackFonts = "-apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif"

// Tokens is what the email needs of tokens.json.
type Tokens struct {
	Colors map[string]string
	Family string
	Types  map[string]TypeStyle
	Radii  map[string]int
}

// TypeStyle is one of the design system's type styles, in pixels.
type TypeStyle struct {
	Size       int
	LineHeight float64
	Weight     int
}

// ParseTokens reads tokens.json, resolving colour references ({accent}).
func ParseTokens(data []byte) (Tokens, error) {
	var raw struct {
		Color struct {
			Tokens []struct{ Name, Value string } `json:"tokens"`
		} `json:"color"`
		Radius struct {
			Tokens []struct{ Name, Value string } `json:"tokens"`
		} `json:"radius"`
		Type struct {
			Families map[string]string `json:"families"`
			Groups   []struct {
				Family string `json:"family"`
				Styles []struct {
					Name       string  `json:"name"`
					FontSize   string  `json:"fontSize"`
					LineHeight float64 `json:"lineHeight"`
					FontWeight int     `json:"fontWeight"`
				} `json:"styles"`
			} `json:"groups"`
		} `json:"type"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Tokens{}, err
	}

	t := Tokens{Colors: map[string]string{}, Types: map[string]TypeStyle{}, Radii: map[string]int{}}
	for _, r := range raw.Radius.Tokens {
		if px, err := strconv.Atoi(strings.TrimSuffix(r.Value, "px")); err == nil {
			t.Radii[r.Name] = px
		}
	}
	values := map[string]string{}
	for _, c := range raw.Color.Tokens {
		values[c.Name] = c.Value
	}
	for name := range values {
		v, err := resolve(values, name, 0)
		if err != nil {
			return Tokens{}, err
		}
		t.Colors[name] = v
	}
	for _, g := range raw.Type.Groups {
		if t.Family == "" {
			t.Family = raw.Type.Families[g.Family]
		}
		for _, s := range g.Styles {
			size, err := strconv.Atoi(strings.TrimSuffix(s.FontSize, "px"))
			if err != nil {
				return Tokens{}, fmt.Errorf("type style %s: font size %q", s.Name, s.FontSize)
			}
			t.Types[s.Name] = TypeStyle{Size: size, LineHeight: s.LineHeight, Weight: s.FontWeight}
		}
	}

	return t, nil
}

func resolve(values map[string]string, name string, depth int) (string, error) {
	v, ok := values[name]
	if !ok || depth > 8 {
		return "", fmt.Errorf("colour token %q is missing or loops", name)
	}
	if strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
		return resolve(values, strings.Trim(v, "{}"), depth+1)
	}
	if len(v) != 7 || v[0] != '#' {
		return "", fmt.Errorf("colour token %q is %q, not #RRGGBB", name, v)
	}

	return strings.ToUpper(v), nil
}

// Palette is the email's colours of one mode, by role.
func (t Tokens) Palette(roles map[string]string) (map[string]string, error) {
	p := map[string]string{}
	for _, role := range Roles {
		v, ok := t.Colors[roles[role]]
		if !ok {
			return nil, fmt.Errorf("role %s: no colour token %q", role, roles[role])
		}
		p[role] = v
	}

	return p, nil
}

// FontStack is the design system's family followed by system fonts.
func (t Tokens) FontStack() string {
	family := strings.TrimSuffix(strings.TrimSpace(t.Family), "sans-serif")
	family = strings.TrimSuffix(strings.TrimSpace(family), ",")

	return family + ", " + fallbackFonts
}

// GenerateEmailStyle writes the Go source of the email's colours and type
// for package pkg from tokens.json.
func GenerateEmailStyle(tokensJSON []byte, pkg string) ([]byte, error) {
	t, err := ParseTokens(tokensJSON)
	if err != nil {
		return nil, err
	}
	light, err := t.Palette(LightRoles)
	if err != nil {
		return nil, err
	}
	dark, err := t.Palette(DarkRoles)
	if err != nil {
		return nil, err
	}

	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by go run ../scripts/emailstyle from resources/design-system/tokens.json; DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "package %s\n\n", pkg)
	palette := func(name string, p map[string]string) {
		fmt.Fprintf(&b, "var %s = palette{\n", name)
		for _, role := range Roles {
			fmt.Fprintf(&b, "%s: %q,\n", role, p[role])
		}
		fmt.Fprintf(&b, "}\n\n")
	}
	palette("lightPalette", light)
	palette("darkPalette", dark)
	fmt.Fprintf(&b, "const fontStack = %q\n\n", t.FontStack())
	fmt.Fprintf(&b, "var typeStyles = map[string]typeStyle{\n")
	for _, name := range TypeStyles {
		s, ok := t.Types[name]
		if !ok {
			return nil, fmt.Errorf("no type style %q", name)
		}
		fmt.Fprintf(&b, "%q: {Size: %d, LineHeight: %s, Weight: %d},\n", name, s.Size, strconv.FormatFloat(s.LineHeight, 'f', -1, 64), s.Weight)
	}
	fmt.Fprintf(&b, "}\n\n")
	fmt.Fprintf(&b, "var radii = map[string]int{\n")
	for _, name := range Radii {
		px, ok := t.Radii[name]
		if !ok {
			return nil, fmt.Errorf("no radius %q", name)
		}
		fmt.Fprintf(&b, "%q: %d,\n", name, px)
	}
	fmt.Fprintf(&b, "}\n")

	return format.Source(b.Bytes())
}

// Contrast is the WCAG contrast ratio of two #RRGGBB colours.
func Contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}

	return (la + 0.05) / (lb + 0.05)
}

func luminance(hex string) float64 {
	channel := func(i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}

		return math.Pow((c+0.055)/1.055, 2.4)
	}

	return 0.2126*channel(1) + 0.7152*channel(3) + 0.0722*channel(5)
}
