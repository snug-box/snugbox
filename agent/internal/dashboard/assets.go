// Package dashboard holds the browser assets shared by the local CLI and the
// product site's sample audit. All observations come from Go report objects.
package dashboard

import (
	"embed"
	"io/fs"
)

//go:embed web
var files embed.FS

// Assets serves the embedded investigation files from their web root.
func Assets() fs.FS { f, _ := fs.Sub(files, "web"); return f }
