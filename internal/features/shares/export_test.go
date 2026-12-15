package shares

import (
	"io"

	"github.com/Aditya190803/openhex/internal/web"
)

// SetOpenFile replaces how files are read from TrueNAS and returns a function that puts it back.
func SetOpenFile(f func(c *web.Ctx) (func(full, name string) (io.ReadCloser, error), bool)) func() {
	old := openFile
	openFile = f
	return func() { openFile = old }
}
