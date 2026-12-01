package web

import "embed"

// Assets holds the embedded vanilla HTML, CSS, and JS frontend files.
//
//go:embed index.html css js
var Assets embed.FS
