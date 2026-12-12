package main

import (
	"testing"

	"github.com/BigJk/snd/internal/printing/tcp"
)

// Regression test for https://github.com/BigJk/snd/issues/96: TCP Printing was
// implemented but never registered, so it was missing from the printer list.
func TestDesktopPrintersContainTCP(t *testing.T) {
	want := (&tcp.TCP{}).Name()
	seen := map[string]bool{}

	for _, p := range desktopPrinters() {
		if seen[p.Name()] {
			t.Fatalf("printer %q is registered twice", p.Name())
		}
		seen[p.Name()] = true
	}

	if !seen[want] {
		t.Fatalf("desktop printers don't contain %q, got %v", want, seen)
	}
}
