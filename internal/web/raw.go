package web

import "io/fs"

type written struct{}

// Written is what a handler returns when it wrote the reply itself on c.W
// (a picture or a file rather than JSON), so nothing more is written.
var Written any = written{}

// Static returns OpenHex's own interface files (the embedded static folder),
// for handlers that serve one of them, such as a bundled app logo.
func Static() fs.FS {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the folder is embedded at build time
	}
	return sub
}
