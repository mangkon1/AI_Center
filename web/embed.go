// Package web embeds the single-page UI (HTML, CSS, JS, fonts and icons) into
// the executable so AI_Center.exe is fully self-contained.
package web

import "embed"

// Files contains every file served under / and /assets/.
//
//go:embed index.html assets
var Files embed.FS
