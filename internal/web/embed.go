package web

import "embed"

// DistFS embeds the built frontend bundle (or placeholder) into the single Go binary.
//
//go:embed all:dist
var DistFS embed.FS
