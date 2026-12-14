// Package web embeds the built React app (web/dist) into the palla binary.
package web

import "embed"

// Dist holds the contents of web/dist. Run `npm run build` in web/ to fill it;
// with only .gitkeep present the server answers 503 web_not_built.
//
//go:embed all:dist
var Dist embed.FS
