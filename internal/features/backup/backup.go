// Package backup holds OpenHex's backup API routes. Routes register in init()
// with web.Handle; see ARCHITECTURE.md.
package backup

import "github.com/Aditya190803/openhex/internal/web"

var _ = web.Handle
