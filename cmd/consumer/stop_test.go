package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	roleVar  = "CONSUMER_TEST_ROLE"
	limitVar = "CONSUMER_TEST_STOP_LIMIT"

	stuckLog  = "stuck on purpose"
	stopLog   = "todo-consumer: stopping"
	forcedLog = "todo-consumer: stop takes too long"

	exitedCleanly  = "exit status 0"
	exitedAtOnce   = "exit status 1"
	endedBySIGTERM = "signal: terminated"
)

// TestMain lets this binary play the consumer, because exit codes and signals
// can only be seen from another process. See startChild.
func TestMain(m *testing.M) {
	switch os.Getenv(roleVar) {
	case "main":
		main()
	case "stuck":
		limit, err := time.ParseDuration(os.Getenv(limitVar))
		if err != nil {
			log.Fatalf("parse %s: %v", limitVar, err)
		}
		stopOnSignal(limit)
		log.Print(stuckLog)
		select {}
	default:
		os.Exit(m.Run())
	}
}

// child is this test binary running as another process.
type child struct {
	t      *testing.T
	cmd    *exec.Cmd
	exited chan struct{} // closed once cmd has been waited for

	mu  sync.Mutex
	out bytes.Buffer
}

func (c *child) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}

func (c *child) output() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}

// startChild runs a role of TestMain. The child is gone when the test ends.
func startChild(t *testing.T, role string, env ...string) *child {
	t.Helper()
	c := &child{t: t, cmd: exec.Command(os.Args[0]), exited: make(chan struct{})}
	c.cmd.Env = append(append(os.Environ(), roleVar+"="+role), env...)
	c.cmd.Stdout, c.cmd.Stderr = c, c
	if err := c.cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	go func() {
		defer close(c.exited)
		var exit *exec.ExitError // waitExit reports how it ended
		if err := c.cmd.Wait(); err != nil && !errors.As(err, &exit) {
			t.Errorf("wait for child: %v", err)
		}
	}()
	t.Cleanup(func() {
		if err := c.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill child: %v", err)
		}
		<-c.exited
		if t.Failed() {
			t.Logf("output of child %s:\n%s", role, c.output())
		}
	})
	return c
}

func (c *child) signal(sig os.Signal) {
	c.t.Helper()
	if err := c.cmd.Process.Signal(sig); err != nil {
		c.t.Fatalf("send %v: %v", sig, err)
	}
}

func (c *child) waitLog(text string) {
	c.t.Helper()
	eventually(c.t, 10*time.Second, fmt.Sprintf("log line %q", text), func() bool {
		return strings.Contains(c.output(), text)
	})
}

// waitExit fails the test unless the child ends as want says, within limit.
func (c *child) waitExit(limit time.Duration, want string) {
	c.t.Helper()
	start := time.Now()
	select {
	case <-c.exited:
	case <-time.After(limit):
		c.t.Fatalf("child still runs after %s, want %q", limit, want)
	}
	c.t.Logf("child ended after %s: %s", time.Since(start).Round(time.Millisecond), c.cmd.ProcessState)
	if got := c.cmd.ProcessState.String(); got != want {
		c.t.Fatalf("child ended with %q, want %q", got, want)
	}
}

// eventually polls cond and fails the test when it stays false for limit.
func eventually(t *testing.T, limit time.Duration, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s within %s", what, limit)
		}
	}
}

// silentServer accepts connections and never answers. connected returns once
// a client is there.
func silentServer(t *testing.T) (addr string, connected func()) {
	t.Helper()
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String(), func() {
		t.Helper()
		if err := ln.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatalf("limit accept: %v", err)
		}
		conn, err := ln.Accept()
		if err != nil {
			t.Fatalf("wait for a connection: %v", err)
		}
		t.Cleanup(func() { conn.Close() })
	}
}

func TestStopped(t *testing.T) {
	running := t.Context()
	signalled, cancel := context.WithCancel(running)
	cancel()
	fetchErr := errors.New("broker gone")
	for _, tc := range []struct {
		name string
		ctx  context.Context
		err  error
		want bool
	}{
		{"cancelled by the signal", signalled, fmt.Errorf("fetch message: %w", context.Canceled), true},
		{"cancelled without a signal", running, fmt.Errorf("fetch message: %w", context.Canceled), false},
		{"fetch error", running, fetchErr, false},
		{"fetch error as the signal comes", signalled, fetchErr, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := stopped(tc.ctx, tc.err); got != tc.want {
				t.Errorf("stopped = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestSignalDuringStart(t *testing.T) {
	addr, connected := silentServer(t)
	c := startChild(t, "main", "REDIS_ADDR="+addr, "TODO_DATABASE_URL=postgres://unused")
	connected()
	c.signal(syscall.SIGTERM)
	c.waitExit(2*time.Second, endedBySIGTERM)
}

func TestSecondSignal(t *testing.T) {
	t.Run("while the stop runs", func(t *testing.T) {
		c := startChild(t, "stuck", limitVar+"=1m")
		c.waitLog(stuckLog)
		c.signal(syscall.SIGTERM)
		c.waitLog(stopLog)
		c.signal(syscall.SIGTERM)
		c.waitExit(2*time.Second, exitedAtOnce)
	})

	t.Run("straight after the first", func(t *testing.T) {
		// Losing the second signal is a matter of timing, so one run proves little.
		for range 20 {
			c := startChild(t, "stuck", limitVar+"=1m")
			c.waitLog(stuckLog)
			c.signal(syscall.SIGTERM)
			c.signal(os.Interrupt) // another kind: the system merges two pending SIGTERMs into one
			c.waitExit(2*time.Second, exitedAtOnce)
		}
	})
}

func TestStopLimit(t *testing.T) {
	c := startChild(t, "stuck", limitVar+"=100ms")
	c.waitLog(stuckLog)
	c.signal(os.Interrupt) // the other tests send SIGTERM
	c.waitExit(5*time.Second, exitedCleanly)
	c.waitLog(forcedLog)
}
