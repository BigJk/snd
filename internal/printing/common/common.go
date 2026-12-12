// Package common lists the printers that work on every platform S&D supports.
//
// These printers only depend on Go itself (files, HTTP or raw TCP sockets) and
// need no platform specific driver, library or build tag. They are registered
// by every entry point (desktop, headless, Docker and Android), so a new
// platform independent printer only has to be added here to show up
// everywhere.
package common

import (
	"github.com/BigJk/snd/internal/printing"
	"github.com/BigJk/snd/internal/printing/dump"
	"github.com/BigJk/snd/internal/printing/remote"
	"github.com/BigJk/snd/internal/printing/tcp"
)

// Printers returns new instances of all platform independent printers.
func Printers() []printing.Printer {
	return []printing.Printer{
		&remote.Remote{},
		&dump.Dump{},
		&tcp.TCP{},
	}
}
