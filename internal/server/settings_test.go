package server

import (
	"testing"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/internal/database/memory"
	"github.com/BigJk/snd/internal/printing/common"
)

// A saved TCP printer configuration has to survive a restart. ensureSettings
// replaces printer types that aren't registered, which is how a missing
// registration of TCP Printing also wiped saved TCP configurations.
func TestEnsureSettingsKeepsTCPPrinterConfig(t *testing.T) {
	saved := DefaultSettings()
	saved.PrinterType = "TCP Printing"
	saved.PrinterEndpoint = "192.0.2.10:9100"
	saved.PrinterWidth = 576

	db := memory.New()
	if err := db.SaveSettings(saved); err != nil {
		t.Fatal(err)
	}

	var options []Option
	for _, p := range common.Printers() {
		options = append(options, WithPrinter(p))
	}

	s, err := New(db, options...)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ensureSettings(); err != nil {
		t.Fatal(err)
	}

	got, err := db.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.PrinterType != saved.PrinterType || got.PrinterEndpoint != saved.PrinterEndpoint || got.PrinterWidth != saved.PrinterWidth {
		t.Fatalf("printer settings changed on restart: got %q %q %d", got.PrinterType, got.PrinterEndpoint, got.PrinterWidth)
	}
}

func TestEnsureSettingsResetsUnknownPrinterType(t *testing.T) {
	saved := snd.Settings{PrinterType: "TCP Printing", PrinterEndpoint: "192.0.2.10:9100", PrinterWidth: 576}

	db := memory.New()
	if err := db.SaveSettings(saved); err != nil {
		t.Fatal(err)
	}

	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ensureSettings(); err != nil {
		t.Fatal(err)
	}

	got, _ := db.GetSettings()
	if got.PrinterType != DefaultSettings().PrinterType {
		t.Fatalf("unregistered printer type wasn't reset: %q", got.PrinterType)
	}
	if got.PrinterWidth != 576 {
		t.Fatalf("printer width should be kept, got %d", got.PrinterWidth)
	}
}
