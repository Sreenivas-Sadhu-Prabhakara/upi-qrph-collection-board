// Command upi-qrph-collection-board is a doorstep collection register for a
// small field-service firm.
//
// A technician finishes a job, shows the customer a QR code for that invoice,
// and marks the invoice paid. The owner looks at a board that says what each
// technician collected that day, how much of it was cash and how much digital,
// and which invoices nobody has recorded anything against.
//
// WHAT IT CANNOT DO. It cannot tell whether money arrived. It makes no outbound
// network call of any kind: there is no payment service provider, no webhook,
// no bank connection, no telemetry and no update check. A UPI application tells
// this tool nothing. So "paid" here is always one named person's attestation,
// at a recorded time, against a reference they typed — never a confirmed
// receipt. The tool is an audit trail, and it is careful never to read as
// anything more.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./upi-qrph-collection-board-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("upi-qrph-collection-board: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("UPI / QR Ph collection board")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere, and nothing can confirm a payment arrived")
	out.Printf("            every \"paid\" here is somebody's attestation; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
