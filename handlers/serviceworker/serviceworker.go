// Package serviceworker serves the service worker at /sw.js, the root, so
// that it may handle every page (ADR 0014).
package serviceworker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"

	"go.laravel.com/vite"
	"go.laravel.com/web"

	"app/resources"
)

func Show(r *web.Request) *web.Response {
	build, _ := vite.From(r.Context()).ManifestHash()

	return web.Text(string(script(build))).
		WithHeader("Content-Type", "text/javascript; charset=utf-8").
		// Browsers check for a new worker on every visit; the version
		// below tells them whether there is one.
		WithHeader("Cache-Control", "no-cache")
}

// script is the worker with its version: a hash of the worker and of the
// build's manifest, so a new build (new assets, a new Offline page) installs
// a new worker. Without a build (the dev server) only the worker counts.
func script(build string) []byte {
	hash := sha256.New()
	hash.Write(resources.ServiceWorker)
	hash.Write([]byte(build))
	version := hex.EncodeToString(hash.Sum(nil))[:16]

	return bytes.Replace(resources.ServiceWorker, []byte("__VERSION__"), []byte(version), 1)
}
