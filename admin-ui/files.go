// Package adminui holds the files that the program needs at run time.
package adminui

import "embed"

// Files are the templates, the texts, the style sheets and the scripts.
//
//go:embed templates/*.html texts/*.json static/*.css static/*.js
var Files embed.FS
