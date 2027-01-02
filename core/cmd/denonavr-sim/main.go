//go:build linux || darwin

// denonavr-sim runs a simulated Denon or Marantz receiver (core/internal/sim/denonavr) for
// Rimokon's tests. Test-only: it isn't packaged.
//
//	denonavr-sim [--host 127.0.0.1] [--port 0]
//
// A port of 0, the default, is a free one, which the first line says:
//
//	Denon receiver simulator on 127.0.0.1:40125
//
// It serves until SIGINT or SIGTERM, on a loopback address only.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/sim/denonavr"
)

func main() {
	var opts denonavr.Options
	flag.StringVar(&opts.Host, "host", "127.0.0.1", "the address to serve on")
	flag.IntVar(&opts.Port, "port", 0, "the port (a real one's is 23; 0 picks one)")
	flag.Parse()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	sim, err := denonavr.Start(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "denonavr-sim:", err)
		os.Exit(1)
	}
	fmt.Printf("Denon receiver simulator on %s:%d\n", sim.Host(), sim.Port())
	<-stop
	sim.Close()
}
