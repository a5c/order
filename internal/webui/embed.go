// Package webui embeds the built dashboard. Run `make web` before building orderd.
package webui

import "embed"

// Dist is the Vite build output. The directory is produced by `make web`
// and is not committed.
//
//go:embed all:dist
var Dist embed.FS
