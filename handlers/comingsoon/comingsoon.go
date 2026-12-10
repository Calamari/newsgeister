// Package comingsoon shows the areas of the app that later phases build.
package comingsoon

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Friends(r *web.Request) *web.Response {
	return page("friends", "Friends", "Follow friends and see what they recommend. Friends never change how your own stream is ranked.")
}

func Stats(r *web.Request) *web.Response {
	return page("stats", "Stats", "See what arrived, what you read, and how your limits shape the stream.")
}

func Agent(r *web.Request) *web.Response {
	return page("agent", "Agent", "Tell the agent what is wrong with a story, and it proposes changes to your sources and limits.")
}

func page(area, title, text string) *web.Response {
	return inertia.Render("ComingSoon", inertia.Props{"area": area, "title": title, "text": text})
}
