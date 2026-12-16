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

// ServiceWorker is the service worker's source; handlers/serviceworker
// serves it at /sw.js with its version filled in.
//
//go:embed serviceworker/sw.js
var ServiceWorker []byte

// ThemeColor is the design system's `ground` token, for the browser's
// theme colour and the installed app's title bar and splash screen (they
// show the page background). A test keeps it equal to tokens.json.
const ThemeColor = "#F3F5FA"

// LLMs is the llms.txt template, which tells language models what
// NewsGeister is (handlers/llmstxt serves it at /llms.txt).
//
//go:embed llms/llms.txt
var LLMs string
