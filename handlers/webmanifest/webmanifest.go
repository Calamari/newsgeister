// Package webmanifest serves the web app manifest, which lets browsers
// install NewsGeister as an app (docs/how-to/pwa.md).
package webmanifest

import (
	"go.laravel.com/config"
	"go.laravel.com/web"

	applegal "app/legal"
	"app/resources"
)

type Icon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose,omitempty"`
}

type Shortcut struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type Manifest struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	ShortName       string     `json:"short_name"`
	Description     string     `json:"description"`
	Lang            string     `json:"lang"`
	Dir             string     `json:"dir"`
	StartURL        string     `json:"start_url"`
	Scope           string     `json:"scope"`
	Display         string     `json:"display"`
	BackgroundColor string     `json:"background_color"`
	ThemeColor      string     `json:"theme_color"`
	Categories      []string   `json:"categories"`
	Icons           []Icon     `json:"icons"`
	Shortcuts       []Shortcut `json:"shortcuts"`
}

func Show(r *web.Request) *web.Response {
	name := config.From(r).App.Name

	return web.JSON(Manifest{
		ID:        "/",
		Name:      name,
		ShortName: name,
		Description: applegal.Pick(r,
			"The news you follow, without the noise: your own sources in one calm stream.",
			"Die Nachrichten, denen du folgst, ohne das Rauschen: deine eigenen Quellen in einem ruhigen Stream."),
		Lang: applegal.Lang(r),
		Dir:  "ltr",
		// The installed app opens on the stream; signed out, that sends
		// people to sign in, and back to the stream after. The id stays
		// "/", so installs from before keep being the same app.
		StartURL:        "/stream",
		Scope:           "/",
		Display:         "standalone",
		BackgroundColor: resources.ThemeColor,
		ThemeColor:      resources.ThemeColor,
		Categories:      []string{"news"},
		Icons: []Icon{
			{Src: "/icons/icon.svg", Sizes: "any", Type: "image/svg+xml"},
			{Src: "/icons/icon-192.png", Sizes: "192x192", Type: "image/png"},
			{Src: "/icons/icon-512.png", Sizes: "512x512", Type: "image/png"},
			{Src: "/icons/maskable-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
		},
		Shortcuts: []Shortcut{
			{Name: "Stream", URL: "/stream"},
			{Name: applegal.Pick(r, "Saved", "Gemerkt"), URL: "/saved"},
		},
	}).WithHeader("Content-Type", "application/manifest+json")
}
