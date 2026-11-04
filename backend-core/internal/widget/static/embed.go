package static

import (
	"embed"
	"io/fs"
)

//go:embed dist
var embedded embed.FS

// Assets returns the build output rooted at its manifest. Placeholder files keep
// local Go builds working before the widget build has run.
func Assets() fs.FS {
	assets, _ := fs.Sub(embedded, "dist")
	return assets
}
