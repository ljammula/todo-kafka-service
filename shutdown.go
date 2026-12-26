package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second

	// drainLimit is how long a stop waits for running requests. The longest
	// POST /todos takes 14 s once its body is read.
	drainLimit = 15 * time.Second

	// closeLimit is for closing the clients after that. The two together
	// must stay under the promised 17 s.
	closeLimit = time.Second
)

// stopLimits is passed in so that tests need not wait for the real limits.
type stopLimits struct{ drain, close time.Duration }

func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: readHeaderTimeout}
}

// stopContext returns a context that the first SIGTERM or interrupt cancels.
// A second one ends the process at once.
//
// Call it only once the API listens: until then Go's default action ends the
// process on a signal, even while a connection to Redis or Postgres hangs.
func stopContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	// Two slots, so a second signal straight after the first is not lost.
	// signal.NotifyContext has only one and can drop it.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		cancel()
		<-signals
		log.Fatal("second signal: exiting without waiting")
	}()
	return ctx
}

// serveUntilStopped serves on ln until ctx ends, lets running requests
// finish, then closes clients. It returns an error if serving fails or a
// limit is reached. It then waits for nothing more: what still runs is meant
// to end with the process.
func serveUntilStopped(ctx context.Context, srv *http.Server, ln net.Listener, limits stopLimits, clients []io.Closer) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}

	log.Printf("stopping: waiting up to %s for running requests", limits.drain)
	// ctx has already ended, so the drain needs a context without its cancel.
	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limits.drain)
	defer cancel()
	err := srv.Shutdown(drainCtx)
	if err != nil {
		// Shutdown can miss a request that ended in its last 0.5 s, so look once more.
		err = srv.Shutdown(drainCtx)
	}
	if err != nil {
		if closeErr := srv.Close(); closeErr != nil {
			log.Printf("close connections: %v", closeErr)
		}
		return fmt.Errorf("gave up waiting for running requests: %w", err)
	}
	return closeClients(clients, limits.close)
}

// closeClients closes the last client first, as defers would, and gives up
// after limit. By now every request has its response, so an error from a
// Close is logged and does not fail the stop.
func closeClients(clients []io.Closer, limit time.Duration) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, client := range slices.Backward(clients) {
			if err := client.Close(); err != nil {
				log.Printf("close %T: %v", client, err)
			}
		}
	}()
	select {
	case <-done:
		return nil
	case <-time.After(limit):
		return fmt.Errorf("gave up closing clients after %s", limit)
	}
}
