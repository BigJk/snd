package tcp

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"io"
	"math/rand"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/BigJk/snd/thermalprinter/epson"
)

// fakePrinter is a local TCP server that records every connection's data.
type fakePrinter struct {
	listener net.Listener
	jobs     chan []byte
	errs     chan error
}

func newFakePrinter(t *testing.T, network, address string) *fakePrinter {
	t.Helper()

	listener, err := net.Listen(network, address)
	if err != nil {
		t.Skipf("can't listen on %s %s: %v", network, address, err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	p := &fakePrinter{
		listener: listener,
		jobs:     make(chan []byte, 16),
		errs:     make(chan error, 16),
	}

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
				got, err := io.ReadAll(conn)
				if err != nil {
					p.errs <- err
					return
				}
				p.jobs <- got
			}(conn)
		}
	}()

	return p
}

func (p *fakePrinter) endpoint() string {
	return p.listener.Addr().String()
}

func (p *fakePrinter) nextJob(t *testing.T) []byte {
	t.Helper()
	select {
	case err := <-p.errs:
		t.Fatal(err)
	case got := <-p.jobs:
		return got
	case <-time.After(30 * time.Second):
		t.Fatal("printer didn't receive a job")
	}
	return nil
}

func TestPrintWritesDataAndClosesConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	want := []byte{0x1b, 0x40, 0x00, 0xff, 0x0a}
	gotCh := make(chan []byte, 1)
	errCh := make(chan error, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()

		// io.ReadAll only returns once the client closed the connection.
		got, err := io.ReadAll(conn)
		if err != nil {
			errCh <- err
			return
		}
		gotCh <- got
	}()

	printer := &TCP{}
	if err := printer.Print(listener.Addr().String(), nil, want); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-errCh:
		t.Fatal(err)
	case got := <-gotCh:
		if !bytes.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("connection wasn't closed")
	}
}

func TestPrintRequiresHostPortEndpoint(t *testing.T) {
	printer := &TCP{}
	if err := printer.Print("printer", nil, nil); err == nil {
		t.Fatal("expected endpoint syntax error")
	}
}

func TestPrintRejectsInvalidEndpoints(t *testing.T) {
	cases := []string{
		"",
		"   ",
		"printer",
		"192.168.188.14",
		"192.168.188.14:",
		":9100",
		"192.168.188.14:0",
		"192.168.188.14:70000",
		"192.168.188.14:-1",
		"192.168.188.14:notaport",
		"2001:db8::1:9100",
		"http://192.168.188.14:9100",
	}

	printer := &TCP{}
	for _, endpoint := range cases {
		err := printer.Print(endpoint, nil, []byte{0x1b, 0x40})
		if err == nil {
			t.Errorf("endpoint %q: expected error", endpoint)
			continue
		}
		if strings.Contains(err.Error(), "could not connect") {
			t.Errorf("endpoint %q: should be rejected before connecting, got %v", endpoint, err)
		}
	}
}

func TestValidateEndpointAcceptsCommonFormats(t *testing.T) {
	cases := map[string]string{
		"192.168.188.14:9100":         "192.168.188.14:9100",
		" 192.168.188.14:9100\n":      "192.168.188.14:9100",
		"printer.example.local:9100":  "printer.example.local:9100",
		"EPSONC77F84.local:9100":      "EPSONC77F84.local:9100",
		"[2001:db8::1]:9100":          "[2001:db8::1]:9100",
		"[fe80::1%eth0]:9100":         "[fe80::1%eth0]:9100",
		"localhost:65535":             "localhost:65535",
		"printer.example.local:31337": "printer.example.local:31337",
	}

	for in, want := range cases {
		got, err := validateEndpoint(in)
		if err != nil {
			t.Errorf("endpoint %q: unexpected error %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("endpoint %q: got %q, want %q", in, got, want)
		}
	}
}

func TestPrintTransfersBinaryDataUnmodified(t *testing.T) {
	p := newFakePrinter(t, "tcp", "127.0.0.1:0")

	// Every possible byte value, including NUL, CR/LF and non-ASCII bytes that
	// must not be touched by any text or UTF-8 conversion.
	data := []byte{0x1b, 0x40}
	for i := 0; i < 256; i++ {
		data = append(data, byte(i))
	}
	data = append(data, []byte("\r\n\x00\xc3\xa4\xff\xfe")...)

	if err := (&TCP{}).Print(p.endpoint(), nil, data); err != nil {
		t.Fatal(err)
	}

	if got := p.nextJob(t); !bytes.Equal(got, data) {
		t.Fatalf("got %d bytes, want %d bytes unmodified", len(got), len(data))
	}
}

func TestPrintTransfersLargeRasterImage(t *testing.T) {
	p := newFakePrinter(t, "tcp", "127.0.0.1:0")

	// A 576 dots wide (80mm @ 203dpi) and very long receipt, rendered with
	// the same ESC/POS raster command S&D uses for real prints.
	rng := rand.New(rand.NewSource(1))
	img := image.NewRGBA(image.Rect(0, 0, 576, 12000))
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if rng.Intn(2) == 0 {
				img.Set(x, y, color.Black)
			} else {
				img.Set(x, y, color.White)
			}
		}
	}

	buf := &bytes.Buffer{}
	epson.InitPrinter(buf)
	epson.Image(buf, img)
	buf.WriteString(strings.Repeat("\n", 5))
	epson.CutPaper(buf)
	data := buf.Bytes()

	if len(data) < 5*writeChunkSize {
		t.Fatalf("test data too small to cover chunked writes: %d bytes", len(data))
	}

	if err := (&TCP{}).Print(p.endpoint(), img, data); err != nil {
		t.Fatal(err)
	}

	if got := p.nextJob(t); !bytes.Equal(got, data) {
		t.Fatalf("got %d bytes, want %d bytes unmodified", len(got), len(data))
	}
}

func TestPrintTransfersLargeDataFromSlowPrinter(t *testing.T) {
	oldTimeout := writeTimeout
	writeTimeout = time.Second
	t.Cleanup(func() { writeTimeout = oldTimeout })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	// The whole job takes much longer than writeTimeout, but the printer makes
	// progress all the time (like a printer that accepts data at print
	// speed). This must not be treated as a timeout.
	data := bytes.Repeat([]byte{0x1d, 0x76, 0x30, 0x00, 0xaa, 0x55}, 24*1024*1024/6)
	gotCh := make(chan []byte, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			gotCh <- nil
			return
		}
		defer conn.Close()

		got := make([]byte, 0, len(data))
		chunk := make([]byte, 256*1024)
		for {
			n, err := io.ReadFull(conn, chunk)
			got = append(got, chunk[:n]...)
			if err != nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		gotCh <- got
	}()

	start := time.Now()
	if err := (&TCP{}).Print(listener.Addr().String(), nil, data); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)

	if got := <-gotCh; !bytes.Equal(got, data) {
		t.Fatalf("got %d bytes, want %d bytes", len(got), len(data))
	}
	if elapsed < 2*writeTimeout {
		t.Logf("transfer finished in %v, throttling had little effect on this system", elapsed)
	}
}

func TestPrintMultipleConsecutiveJobs(t *testing.T) {
	p := newFakePrinter(t, "tcp", "127.0.0.1:0")
	printer := &TCP{}

	for i := 0; i < 5; i++ {
		data := append([]byte{0x1b, 0x40}, bytes.Repeat([]byte{byte(i), 0x00, 0xff}, 1000*(i+1))...)
		if err := printer.Print(p.endpoint(), nil, data); err != nil {
			t.Fatalf("job %d: %v", i, err)
		}
		if got := p.nextJob(t); !bytes.Equal(got, data) {
			t.Fatalf("job %d: got %d bytes, want %d bytes", i, len(got), len(data))
		}
	}
}

func TestPrintIPv6(t *testing.T) {
	p := newFakePrinter(t, "tcp6", "[::1]:0")

	if !strings.HasPrefix(p.endpoint(), "[::1]:") {
		t.Fatalf("unexpected listener address %q", p.endpoint())
	}

	data := []byte{0x1b, 0x40, 'I', 'P', 'v', '6', '\n'}
	if err := (&TCP{}).Print(p.endpoint(), nil, data); err != nil {
		t.Fatal(err)
	}
	if got := p.nextJob(t); !bytes.Equal(got, data) {
		t.Fatalf("got %v, want %v", got, data)
	}
}

func TestPrintHostname(t *testing.T) {
	p := newFakePrinter(t, "tcp4", "127.0.0.1:0")
	_, port, _ := net.SplitHostPort(p.endpoint())

	data := []byte{0x1b, 0x40, 'h', 'o', 's', 't', '\n'}
	if err := (&TCP{}).Print(net.JoinHostPort("localhost", port), nil, data); err != nil {
		t.Skipf("localhost doesn't resolve to 127.0.0.1 here: %v", err)
	}
	if got := p.nextJob(t); !bytes.Equal(got, data) {
		t.Fatalf("got %v, want %v", got, data)
	}
}

func TestPrintUnreachablePort(t *testing.T) {
	// Reserve a port and close it again so that nothing is listening there.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := listener.Addr().String()
	_ = listener.Close()

	err = (&TCP{}).Print(endpoint, nil, []byte{0x1b, 0x40})
	if err == nil {
		t.Fatal("expected connection error")
	}
	if !strings.Contains(err.Error(), "could not connect") || !strings.Contains(err.Error(), endpoint) {
		t.Fatalf("error should explain the connection problem and name the endpoint: %v", err)
	}
}

func TestPrintConnectTimeout(t *testing.T) {
	oldTimeout := dialTimeout
	dialTimeout = 200 * time.Millisecond
	t.Cleanup(func() { dialTimeout = oldTimeout })

	// 192.0.2.0/24 (TEST-NET-1) is reserved for documentation and not routed.
	start := time.Now()
	err := (&TCP{}).Print("192.0.2.1:9100", nil, []byte{0x1b, 0x40})
	if err == nil {
		t.Fatal("expected connection error")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("connect timeout not respected, took %v", elapsed)
	}
}

func TestPrintWriteErrorWhenPrinterResetsConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		// Abort the connection with a reset, like a printer that is switched
		// off or loses network in the middle of a job.
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetLinger(0)
		}
		_ = conn.Close()
	}()

	data := bytes.Repeat([]byte{0x00, 0xff}, 32*1024*1024)
	err = (&TCP{}).Print(listener.Addr().String(), nil, data)
	if err == nil {
		t.Fatal("expected write error")
	}
	if !strings.Contains(err.Error(), "could not send data") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPrintWriteTimeoutWhenPrinterStopsReading(t *testing.T) {
	oldTimeout := writeTimeout
	writeTimeout = 300 * time.Millisecond
	t.Cleanup(func() { writeTimeout = oldTimeout })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	release := make(chan struct{})
	defer close(release)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Never read: the socket buffers fill up and writes stall.
		<-release
	}()

	data := bytes.Repeat([]byte{0x1b}, 64*1024*1024)
	start := time.Now()
	err = (&TCP{}).Print(listener.Addr().String(), nil, data)
	if err == nil {
		t.Fatal("expected write timeout")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected a timeout error, got %v", err)
	}
	if !strings.Contains(err.Error(), "bytes sent") {
		t.Fatalf("error should report the transmitted amount: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("write timeout not respected, took %v", elapsed)
	}
}

func TestPrintDrainsDataSentByPrinter(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	data := bytes.Repeat([]byte{0x1b, 0x40, 0x0a}, 100*1024)
	gotCh := make(chan []byte, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			gotCh <- nil
			return
		}
		defer conn.Close()
		// Printers may send status bytes (e.g. automatic status back) that
		// S&D never reads. This must not truncate the job.
		_, _ = conn.Write([]byte{0x14, 0x00, 0x00, 0x0f})
		got, _ := io.ReadAll(conn)
		gotCh <- got
	}()

	if err := (&TCP{}).Print(listener.Addr().String(), nil, data); err != nil {
		t.Fatal(err)
	}
	if got := <-gotCh; !bytes.Equal(got, data) {
		t.Fatalf("got %d bytes, want %d bytes", len(got), len(data))
	}
}

func TestPrintEmptyData(t *testing.T) {
	p := newFakePrinter(t, "tcp", "127.0.0.1:0")

	if err := (&TCP{}).Print(p.endpoint(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := p.nextJob(t); len(got) != 0 {
		t.Fatalf("got %d bytes, want none", len(got))
	}
}

func TestPrinterMetadata(t *testing.T) {
	printer := &TCP{}
	if printer.Name() != "TCP Printing" {
		t.Fatalf("name changed to %q; saved settings refer to the printer by name", printer.Name())
	}
	if printer.Description() == "" {
		t.Fatal("description is empty")
	}
	endpoints, err := printer.AvailableEndpoints()
	if err != nil || endpoints == nil || len(endpoints) != 0 {
		t.Fatalf("expected no discovered endpoints, got %v, %v", endpoints, err)
	}
}
