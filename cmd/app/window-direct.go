//go:build windows
// +build windows

package main

import (
	"github.com/BigJk/snd/internal/printing/windows"
	"github.com/BigJk/snd/internal/server"
)

// This will add the windows direct printing to the
// available printing types. This will only be build
// and executed on Windows systems.
func init() {
	serverOptions = append(serverOptions, server.WithPrinter(&windows.Direct{}), server.WithPrinter(&windows.Image{}))
}
