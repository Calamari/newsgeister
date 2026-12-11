package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var files embed.FS

var Views, _ = fs.Sub(files, "views")

// Legal holds the legal pages' Markdown sources, <lang>/<page>.md
// (internal/legal renders them).
//
//go:embed legal
var legalFiles embed.FS

var Legal, _ = fs.Sub(legalFiles, "legal")
