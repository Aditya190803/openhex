// Package vms holds OpenHex's virtual machine API routes. Routes register in init()
// with web.Handle; see ARCHITECTURE.md.
package vms

import "github.com/Aditya190803/openhex/internal/web"

var _ = web.Handle
