package shares

import (
	"context"
	"io"

	"github.com/Aditya190803/openhex/internal/web"
)

// SetOpenFile replaces how files are read from TrueNAS and returns a function that puts it back.
func SetOpenFile(f func(c *web.Ctx) (func(full, name string) (io.ReadCloser, error), bool)) func() {
	old := openFile
	openFile = f
	return func() { openFile = old }
}

// SetUploadLimit changes the biggest upload taken and returns a function that puts it back.
func SetUploadLimit(n int64) func() {
	old := uploadLimit
	uploadLimit = n
	return func() { uploadLimit = old }
}

// SetSendFile replaces how uploads reach TrueNAS and returns a function that puts it back.
func SetSendFile(f func(c *web.Ctx, ctx context.Context, dest string, body io.Reader, size int64) error) func() {
	old := sendFile
	sendFile = f
	return func() { sendFile = old }
}
