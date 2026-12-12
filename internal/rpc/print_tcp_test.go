package rpc

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/internal/database/memory"
	"github.com/BigJk/snd/internal/printing"
	"github.com/BigJk/snd/internal/printing/common"
	"github.com/BigJk/snd/internal/thermalprinter/epson"
	"github.com/labstack/echo/v4"
)

func newPrintTestServer(t *testing.T, settings snd.Settings) *echo.Echo {
	t.Helper()

	db := memory.New()
	if err := db.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}

	printers := printing.PossiblePrinter{}
	for _, p := range common.Printers() {
		printers[p.Name()] = p
	}

	e := echo.New()
	api := e.Group("/api")
	RegisterPrint(api, api.Group("/extern"), db, printers, nil)
	RegisterPrintCommand(api, db, printers)
	return e
}

func callRPC(t *testing.T, e *echo.Echo, name string, out any) {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/api/"+name, strings.NewReader("[]"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status %d: %s", name, rec.Code, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: could not decode %q: %v", name, rec.Body.String(), err)
		}
	}
}

// Regression test for https://github.com/BigJk/snd/issues/96: the printer
// type dropdown is filled from getPrinter, so TCP Printing has to be listed
// there with its description.
func TestGetPrinterExposesTCPPrinting(t *testing.T) {
	e := newPrintTestServer(t, snd.Settings{})

	var types map[string]string
	callRPC(t, e, "getPrinter", &types)

	desc, ok := types["TCP Printing"]
	if !ok {
		t.Fatalf("getPrinter doesn't contain TCP Printing: %v", types)
	}
	if !strings.Contains(desc, "9100") {
		t.Fatalf("unexpected TCP Printing description: %q", desc)
	}

	var available map[string]map[string]string
	callRPC(t, e, "getAvailablePrinter", &available)
	if _, ok := available["TCP Printing"]; !ok {
		t.Fatalf("getAvailablePrinter doesn't contain TCP Printing: %v", available)
	}
}

// The saved printer settings are used to send the generated ESC/POS bytes
// unmodified to the configured TCP endpoint.
func TestPrintCommandUsesTCPEndpointFromSettings(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	received := make(chan []byte, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			received <- nil
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		data, _ := io.ReadAll(conn)
		received <- data
	}()

	e := newPrintTestServer(t, snd.Settings{
		PrinterType:     "TCP Printing",
		PrinterEndpoint: listener.Addr().String(),
		PrinterWidth:    576,
	})

	callRPC(t, e, "cutPaper", nil)

	want := &bytes.Buffer{}
	epson.CutPaper(want)

	select {
	case got := <-received:
		if !bytes.Equal(got, want.Bytes()) {
			t.Fatalf("printer received % x, want % x", got, want.Bytes())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("printer didn't receive any data")
	}
}
