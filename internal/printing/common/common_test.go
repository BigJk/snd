package common

import (
	"testing"

	"github.com/BigJk/snd/internal/printing/tcp"
)

func TestPrintersContainTCP(t *testing.T) {
	want := (&tcp.TCP{}).Name()

	for _, p := range Printers() {
		if p.Name() == want {
			if _, ok := p.(*tcp.TCP); !ok {
				t.Fatalf("printer %q is %T, want *tcp.TCP", want, p)
			}
			return
		}
	}

	t.Fatalf("platform independent printers don't contain %q", want)
}

func TestPrintersHaveUniqueNames(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Printers() {
		if p.Name() == "" {
			t.Fatalf("printer %T has an empty name", p)
		}
		if seen[p.Name()] {
			t.Fatalf("printer name %q is registered twice", p.Name())
		}
		seen[p.Name()] = true
	}
}
