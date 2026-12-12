package mobile

import (
	"testing"

	"github.com/BigJk/snd/internal/printing/androidbt"
	"github.com/BigJk/snd/internal/printing/androidusb"
	"github.com/BigJk/snd/internal/printing/tcp"
)

// Regression test for https://github.com/BigJk/snd/issues/96: TCP Printing was
// implemented but never registered in the Android backend.
func TestAndroidPrintersContainTCP(t *testing.T) {
	s := NewServerWithAndroidBridges(t.TempDir(), nil, nil, nil, nil)

	seen := map[string]bool{}
	for _, p := range s.printers() {
		if seen[p.Name()] {
			t.Fatalf("printer %q is registered twice", p.Name())
		}
		seen[p.Name()] = true
	}

	for _, want := range []string{(&tcp.TCP{}).Name(), androidusb.PrinterName, androidbt.New(nil).Name()} {
		if !seen[want] {
			t.Fatalf("android printers don't contain %q, got %v", want, seen)
		}
	}
}
