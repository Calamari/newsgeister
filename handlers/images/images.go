// Package images serves the stored copies of articles' pictures from our
// own host, so the browser never asks a publisher for anything
// (docs/how-to/ingest.md, Pictures).
package images

import (
	"net/http"

	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/internal/images"
	"app/services"
)

// Show serves /img/{name}: a picture's variant, which never changes under
// its name (the name is a hash of it). The type is ours, never the
// source's: we encoded it.
func Show(r *web.Request) *web.Response {
	path, ok := images.PathOf(r.PathValue("name"))
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	return web.DiskFile(storage.Use(services.From(r).Pictures.Disk), path).
		WithHeader("Content-Type", "image/webp").
		WithHeader("Cache-Control", "public, max-age=31536000, immutable").
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Cross-Origin-Resource-Policy", "same-origin")
}
