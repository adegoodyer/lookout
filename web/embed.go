// Package web embeds the templates and static assets, so the binary needs nothing beside it.
package web

import "embed"

// FS holds templates/ (all: keeps the _partials, which embed leaves out by default) and static/.
//
//go:embed all:templates static
var FS embed.FS
