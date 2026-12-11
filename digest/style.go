package digest

//go:generate go run ../scripts/emailstyle

import (
	"fmt"
	"html/template"
	"strings"
)

// The email's look: inline styles (mail clients drop or ignore much of a
// <style> block) built from the design tokens in email_style_gen.go, and a
// dark-mode block that overrides them where the client honours
// prefers-color-scheme. No web fonts, no images, tables for layout.

type palette struct {
	Page, Card, Line, Title, Body, Meta, Link, Button, OnButton, Track, Facts, Hype, AI string
}

type typeStyle struct {
	Size       int
	LineHeight float64
	Weight     int
}

// styles are the inline styles of the email's parts.
type styles struct {
	Page, Container, Card, Wordmark, Date, Heading, Intro          template.CSS
	StoryTitle, StoryMeta, What, Why, WhyLabel, Signal, Track, Gap template.CSS
	FillFacts, FillHype, FillAI, Rule, Section, Line, Link, Button template.CSS
	Footer, FooterLink, Preheader                                  template.CSS
}

func font(name string, color string) string {
	t := typeStyles[name]

	return fmt.Sprintf("font-family:%s;font-size:%dpx;line-height:%gpx;font-weight:%d;color:%s;", fontStack,
		t.Size, float64(t.Size)*t.LineHeight, t.Weight, color)
}

func css(parts ...string) template.CSS {
	return template.CSS(strings.Join(parts, ""))
}

// emailStyles are the inline styles, in the light palette.
var emailStyles = func() styles {
	p := lightPalette
	bar := fmt.Sprintf("border-radius:%dpx;", radii["radius-bar"])

	return styles{
		Page:       css("margin:0;padding:0;background-color:", p.Page, ";"),
		Container:  css("width:100%;max-width:600px;"),
		Card:       css("background-color:", p.Card, ";border:1px solid ", p.Line, fmt.Sprintf(";border-radius:%dpx;", radii["radius-xl"])),
		Wordmark:   css(font("wordmark", p.Title), "margin:0;"),
		Date:       css(font("meta", p.Meta), "margin:0;"),
		Heading:    css(font("title-section", p.Title), "margin:0 0 4px 0;"),
		Intro:      css(font("body", p.Body), "margin:0;"),
		StoryTitle: css(font("tile-title-md", p.Title), "text-decoration:none;"),
		StoryMeta:  css(font("meta", p.Meta), "margin:4px 0 0 0;"),
		What:       css(font("body", p.Body), "margin:8px 0 0 0;"),
		Why:        css(font("caption", p.Meta), "margin:8px 0 0 0;"),
		WhyLabel:   css("font-weight:500;color:", p.Link, ";"),
		Signal:     css(font("caption", p.Meta), "padding:0 0 2px 0;"),
		Track:      css("background-color:", p.Track, ";height:4px;line-height:4px;font-size:0;", bar),
		Gap:        css("font-size:0;line-height:0;"),
		FillFacts:  css("background-color:", p.Facts, ";height:4px;line-height:4px;font-size:0;", bar),
		FillHype:   css("background-color:", p.Hype, ";height:4px;line-height:4px;font-size:0;", bar),
		FillAI:     css("background-color:", p.AI, ";height:4px;line-height:4px;font-size:0;", bar),
		Rule:       css("border-top:1px solid ", p.Line, ";font-size:0;line-height:0;"),
		Section:    css(font("body-strong", p.Title), "margin:0;"),
		Line:       css(font("body", p.Body), "margin:4px 0 0 0;"),
		Link:       css("color:", p.Link, ";text-decoration:underline;"),
		Button: css(font("button", p.OnButton), "background-color:", p.Button, ";display:inline-block;padding:10px 16px;text-decoration:none;",
			fmt.Sprintf("border-radius:%dpx;", radii["radius-lg"])),
		Footer:     css(font("caption", p.Meta), "margin:0 0 8px 0;"),
		FooterLink: css("color:", p.Meta, ";text-decoration:underline;"),
		Preheader:  css("display:none;max-height:0;overflow:hidden;opacity:0;font-size:1px;line-height:1px;color:", p.Page, ";"),
	}
}()

// darkCSS restyles the email for readers in dark mode, by the classes the
// view puts next to the inline styles.
var darkCSS = func() template.CSS {
	p := darkPalette
	rules := []struct{ class, decl string }{
		{"ng-page", "background-color:" + p.Page},
		{"ng-card", "background-color:" + p.Card + ";border-color:" + p.Line},
		{"ng-title", "color:" + p.Title},
		{"ng-body", "color:" + p.Body},
		{"ng-meta", "color:" + p.Meta},
		{"ng-link", "color:" + p.Link},
		{"ng-rule", "border-color:" + p.Line},
		{"ng-track", "background-color:" + p.Track},
		{"ng-facts", "background-color:" + p.Facts},
		{"ng-hype", "background-color:" + p.Hype},
		{"ng-ai", "background-color:" + p.AI},
		{"ng-button", "background-color:" + p.Button + ";color:" + p.OnButton},
	}
	var b strings.Builder
	b.WriteString("@media (prefers-color-scheme: dark) {")
	for _, r := range rules {
		decls := strings.Split(r.decl, ";")
		b.WriteString(" ." + r.class + " { ")
		for _, d := range decls {
			b.WriteString(d + " !important; ")
		}
		b.WriteString("}")
	}
	b.WriteString(" }")

	return template.CSS(b.String())
}()
