// Package llmstxt serves /llms.txt (https://llmstxt.org): a short Markdown
// description of NewsGeister and its public pages, for language models
// that are asked about it (docs/how-to/link-previews.md).
package llmstxt

import (
	"strings"
	"text/template"

	"go.laravel.com/config"
	"go.laravel.com/web"

	"app/resources"
)

var page = template.Must(template.New("llms.txt").Parse(resources.LLMs))

func Show(r *web.Request) *web.Response {
	cfg := config.From(r).App
	var out strings.Builder
	if err := page.Execute(&out, map[string]string{
		"Name": cfg.Name,
		"URL":  strings.TrimSuffix(cfg.URL, "/"),
	}); err != nil {
		return web.Fail(err)
	}

	return web.Text(out.String()).
		WithHeader("Content-Type", "text/markdown; charset=utf-8").
		WithHeader("Cache-Control", "public, max-age=3600")
}
