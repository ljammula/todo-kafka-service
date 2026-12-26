package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	// testWait ends a wait for something that should happen soon.
	testWait = 10 * time.Second
	// atOnce is well under the 5 s Redis limit and the 15 s drain limit, so
	// a process that ends within it waited for neither.
	atOnce = 2 * time.Second
)

func TestNewHTTPServer(t *testing.T) {
	if got := newHTTPServer(http.NewServeMux()).ReadHeaderTimeout; got != 5*time.Second {
		t.Fatalf("ReadHeaderTimeout = %v, want 5s", got)
	}
}

func TestStopEndsWithin17Seconds(t *testing.T) {
	if total := drainLimit + closeLimit; total >= 17*time.Second {
		t.Fatalf("drainLimit + closeLimit = %v, want less than the promised 17s", total)
	}
}

func TestServeUntilStopped(t *testing.T) {
	patient := stopLimits{drain: testWait, close: testWait}
	const short = 50 * time.Millisecond

	t.Run("a running request gets its full response", func(t *testing.T) {
		events := &lockedBuffer{}
		running, release := make(chan struct{}), make(chan struct{})
		api := startServing(t, patient, func(w http.ResponseWriter, _ *http.Request) {
			close(running)
			<-release
			fmt.Fprint(w, "full response")
			fmt.Fprintln(events, "handler returned")
		}, &fakeClient{name: "first", events: events}, &fakeClient{name: "last", events: events})

		conn := startGet(t, api.addr, running)
		api.stop()
		waitRefused(t, api.addr)
		close(release)

		if status, body := conn.answer(t); status != http.StatusOK || body != "full response" {
			t.Errorf("response = %d %q, want 200 and the full body", status, body)
		}
		if err := receive(t, "the stop", api.result); err != nil {
			t.Errorf("serveUntilStopped = %v, want nil", err)
		}
		if got, want := events.String(), "handler returned\nlast closed\nfirst closed\n"; got != want {
			t.Errorf("events = %q, want %q", got, want)
		}
	})

	t.Run("a failed Close does not stop the others", func(t *testing.T) {
		events := &lockedBuffer{}
		api := startServing(t, patient, http.NotFound,
			&fakeClient{name: "first", events: events},
			&fakeClient{name: "broken", events: events, err: errors.New("connection lost")},
			&fakeClient{name: "last", events: events})
		api.stop()

		if err := receive(t, "the stop", api.result); err != nil {
			t.Errorf("serveUntilStopped = %v, want nil", err)
		}
		if got, want := events.String(), "last closed\nbroken closed\nfirst closed\n"; got != want {
			t.Errorf("events = %q, want %q", got, want)
		}
	})

	t.Run("a listener that fails is an error", func(t *testing.T) {
		ln := listen(t, "127.0.0.1:0")
		if err := ln.Close(); err != nil {
			t.Fatal(err)
		}
		api := serveOn(t, ln, patient, http.NotFound)
		if err := receive(t, "the error", api.result); !errors.Is(err, net.ErrClosed) {
			t.Errorf("serveUntilStopped = %v, want %v", err, net.ErrClosed)
		}
	})

	t.Run("a handler that never returns", func(t *testing.T) {
		events := &lockedBuffer{}
		running, never := make(chan struct{}), make(chan struct{})
		t.Cleanup(func() { close(never) })
		limits := stopLimits{drain: short, close: testWait}
		api := startServing(t, limits, func(http.ResponseWriter, *http.Request) {
			close(running)
			<-never
		}, &fakeClient{name: "client", events: events})

		conn := startGet(t, api.addr, running)
		stopped := time.Now()
		api.stop()
		if err := receive(t, "the stop", api.result); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("serveUntilStopped = %v, want %v", err, context.DeadlineExceeded)
		}
		if took := time.Since(stopped); took > time.Second {
			t.Errorf("the stop took %v, want at most 1s", took)
		}
		if _, err := conn.answers.ReadByte(); !errors.Is(err, io.EOF) {
			t.Errorf("read from the connection = %v, want it closed (EOF)", err)
		}
		if got := events.String(); got != "" {
			t.Errorf("events = %q, want no client closed", got)
		}
	})

	t.Run("a request that finishes just before the limit", func(t *testing.T) {
		events := &lockedBuffer{}
		running, release := make(chan struct{}), make(chan struct{})
		limits := stopLimits{drain: 950 * time.Millisecond, close: testWait}
		api := startServing(t, limits, func(w http.ResponseWriter, _ *http.Request) {
			close(running)
			<-release
			// The time is the point here, so this must sleep: Shutdown looks
			// for running requests about 0.55 s and then 1.1 s after the stop,
			// and this one has to finish between the first look and the limit.
			time.Sleep(650 * time.Millisecond)
			fmt.Fprint(w, "just in time")
		}, &fakeClient{name: "client", events: events})

		conn := startGet(t, api.addr, running)
		api.stop()
		close(release)
		if status, body := conn.answer(t); status != http.StatusOK || body != "just in time" {
			t.Errorf("response = %d %q, want 200 and the full body", status, body)
		}
		if err := receive(t, "the stop", api.result); err != nil {
			t.Errorf("serveUntilStopped = %v, want nil", err)
		}
		if got, want := events.String(), "client closed\n"; got != want {
			t.Errorf("events = %q, want %q", got, want)
		}
	})

	t.Run("a Close that never returns", func(t *testing.T) {
		running, release, never := make(chan struct{}), make(chan struct{}), make(chan struct{})
		t.Cleanup(func() { close(never) })
		limits := stopLimits{drain: testWait, close: short}
		api := startServing(t, limits, func(w http.ResponseWriter, _ *http.Request) {
			close(running)
			<-release
			fmt.Fprint(w, "full response")
		}, &fakeClient{name: "hanging", events: &lockedBuffer{}, hang: never})

		conn := startGet(t, api.addr, running)
		api.stop()
		close(release)
		if status, body := conn.answer(t); status != http.StatusOK || body != "full response" {
			t.Errorf("response = %d %q, want 200 and the full body", status, body)
		}
		answered := time.Now()
		if err := receive(t, "the stop", api.result); err == nil {
			t.Error("serveUntilStopped = nil, want an error")
		}
		if took := time.Since(answered); took > time.Second {
			t.Errorf("the stop took %v after the response, want at most 1s", took)
		}
	})
}

// TestAPIProcess runs the real binary: signals and exit statuses cannot be
// tested inside the test process.
func TestAPIProcess(t *testing.T) {
	bin := buildAPI(t)

	t.Run("SIGTERM lets a running POST finish", func(t *testing.T) {
		api := startAPI(t, bin, freePort(t), "REDIS_ADDR="+fakeRedis(t))
		api.waitListening(t)
		const body = `{"title":"buy milk"}`
		post := startPost(t, api.addr, len(body))
		api.signal(t, syscall.SIGTERM)
		waitRefused(t, api.addr)
		post.send(t, body)

		status, answer := post.answer(t)
		var todo Todo
		if err := json.Unmarshal([]byte(answer), &todo); err != nil {
			t.Errorf("decode %q: %v", answer, err)
		}
		if status != http.StatusCreated || todo.ID == "" || todo.Title != "buy milk" {
			t.Errorf("response = %d %+v, want 201 with the todo", status, todo)
		}
		if code := api.exitCode(t, testWait); code != 0 {
			t.Errorf("exit status = %d, want 0", code)
		}
	})

	t.Run("a second signal ends it at once", func(t *testing.T) {
		api := startAPI(t, bin, freePort(t), "REDIS_ADDR="+fakeRedis(t))
		api.waitListening(t)
		startPost(t, api.addr, 1)
		api.signal(t, syscall.SIGTERM)
		api.signal(t, os.Interrupt)
		if code := api.exitCode(t, atOnce); code == 0 {
			t.Error("exit status = 0, want a failure")
		}
	})

	t.Run("SIGTERM while Redis does not answer", func(t *testing.T) {
		redisAddr, accepted := silentServer(t)
		api := startAPI(t, bin, freePort(t), "REDIS_ADDR="+redisAddr)
		receive(t, "the Redis connection", accepted)
		api.signal(t, syscall.SIGTERM)
		if code := api.exitCode(t, atOnce); code == 0 {
			t.Error("exit status = 0, want a failure")
		}
	})

	t.Run("SIGTERM while Postgres does not answer", func(t *testing.T) {
		pgAddr, accepted := silentServer(t)
		api := startAPI(t, bin, freePort(t), "REDIS_ADDR="+fakeRedis(t),
			"TODO_DATABASE_URL=postgres://todo@"+pgAddr+"/todo?sslmode=disable")
		receive(t, "the Postgres connection", accepted)
		api.signal(t, syscall.SIGTERM)
		if code := api.exitCode(t, atOnce); code == 0 {
			t.Error("exit status = 0, want a failure")
		}
	})

	t.Run("the port is taken", func(t *testing.T) {
		port := portOf(t, listen(t, ":0"))
		api := startAPI(t, bin, port, "REDIS_ADDR="+fakeRedis(t))
		if code := api.exitCode(t, testWait); code != 1 {
			t.Errorf("exit status = %d, want 1", code)
		}
		// Other startup failures also exit 1.
		if want := "listen on :" + port; !strings.Contains(api.output.String(), want) {
			t.Errorf("output does not contain %q", want)
		}
	})
}

// lockedBuffer collects lines written by one goroutine and read by another.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fakeClient stands in for the Kafka, Redis and Postgres clients.
type fakeClient struct {
	name   string
	events *lockedBuffer
	err    error
	hang   <-chan struct{} // if set, Close returns only once it is closed
}

func (c *fakeClient) Close() error {
	if c.hang != nil {
		<-c.hang
	}
	fmt.Fprintln(c.events, c.name, "closed")
	return c.err
}

// serving is a serveUntilStopped call running inside the test process.
type serving struct {
	addr   string
	stop   context.CancelFunc
	result <-chan error
}

func startServing(t *testing.T, limits stopLimits, h http.HandlerFunc, clients ...io.Closer) serving {
	t.Helper()
	return serveOn(t, listen(t, "127.0.0.1:0"), limits, h, clients...)
}

func serveOn(t *testing.T, ln net.Listener, limits stopLimits, h http.HandlerFunc, clients ...io.Closer) serving {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	result := make(chan error, 1)
	go func() { result <- serveUntilStopped(ctx, newHTTPServer(h), ln, limits, clients) }()
	return serving{addr: ln.Addr().String(), stop: stop, result: result}
}

// apiProcess is the API running as a process of its own.
type apiProcess struct {
	cmd    *exec.Cmd
	addr   string
	output *lockedBuffer
	exited chan struct{} // closed once cmd.ProcessState is set
}

func buildAPI(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute) // a cold build cache is slow
	defer cancel()
	bin := filepath.Join(t.TempDir(), "api")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build the API: %v\n%s", err, out)
	}
	return bin
}

// startAPI starts bin with only PORT and env in its environment. When the
// test ends it kills the process, and shows its output if the test failed.
func startAPI(t *testing.T, bin, port string, env ...string) *apiProcess {
	t.Helper()
	p := &apiProcess{
		cmd:    exec.Command(bin),
		addr:   "127.0.0.1:" + port,
		output: &lockedBuffer{},
		exited: make(chan struct{}),
	}
	p.cmd.Env = append([]string{"PORT=" + port}, env...)
	p.cmd.Stdout, p.cmd.Stderr = p.output, p.output
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("start the API: %v", err)
	}
	waited := make(chan error, 1)
	go func() {
		waited <- p.cmd.Wait()
		close(p.exited)
	}()
	t.Cleanup(func() {
		if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill the API: %v", err)
		}
		// A non-zero exit is the test's to judge; other errors are not.
		var exit *exec.ExitError
		if err := receive(t, "the API to be gone", waited); err != nil && !errors.As(err, &exit) {
			t.Errorf("wait for the API: %v", err)
		}
		if t.Failed() {
			t.Logf("API output:\n%s", p.output)
		}
	})
	return p
}

// waitListening returns once the API accepts connections and handles signals.
func (p *apiProcess) waitListening(t *testing.T) {
	t.Helper()
	waitUntil(t, "the API listens", func() bool {
		return strings.Contains(p.output.String(), "listening on :")
	})
}

func (p *apiProcess) signal(t *testing.T, sig os.Signal) {
	t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		t.Fatalf("send %v: %v", sig, err)
	}
}

// exitCode waits for the process to end. It is -1 if a signal ended it.
func (p *apiProcess) exitCode(t *testing.T, limit time.Duration) int {
	t.Helper()
	select {
	case <-p.exited:
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(limit):
		t.Fatalf("the API still runs after %v", limit)
		return 0
	}
}

// testConn is a client connection that sends a request in steps.
type testConn struct {
	net.Conn
	answers *bufio.Reader
}

func openConn(t *testing.T, addr string) *testConn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, testWait)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(testWait)); err != nil {
		t.Fatal(err)
	}
	return &testConn{Conn: conn, answers: bufio.NewReader(conn)}
}

func (c *testConn) send(t *testing.T, text string) {
	t.Helper()
	if _, err := io.WriteString(c, text); err != nil {
		t.Fatalf("send %q: %v", text, err)
	}
}

func (c *testConn) answer(t *testing.T) (int, string) {
	t.Helper()
	resp, err := http.ReadResponse(c.answers, nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp.StatusCode, string(body)
}

// startGet sends a GET and returns once its handler has closed running.
func startGet(t *testing.T, addr string, running <-chan struct{}) *testConn {
	t.Helper()
	conn := openConn(t, addr)
	conn.send(t, "GET / HTTP/1.1\r\nHost: api\r\n\r\n")
	receive(t, "the handler to run", running)
	return conn
}

// startPost sends the headers of a POST /todos and returns once the handler
// waits for the body: the server answers 100 when the handler first reads it.
func startPost(t *testing.T, addr string, bodySize int) *testConn {
	t.Helper()
	conn := openConn(t, addr)
	conn.send(t, fmt.Sprintf("POST /todos HTTP/1.1\r\nHost: api\r\nContent-Length: %d\r\nExpect: 100-continue\r\n\r\n", bodySize))
	if status, _ := conn.answer(t); status != http.StatusContinue {
		t.Fatalf("status = %d, want 100", status)
	}
	return conn
}

func listen(t *testing.T, addr string) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

func portOf(t *testing.T, ln net.Listener) string {
	t.Helper()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func freePort(t *testing.T) string {
	t.Helper()
	ln := listen(t, ":0")
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return portOf(t, ln)
}

// fakeServer runs handle for each connection and returns its address.
func fakeServer(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	ln := listen(t, "127.0.0.1:0")
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return // the test closed the listener
			}
			go func() {
				defer conn.Close()
				handle(conn)
			}()
		}
	}()
	return ln.Addr().String()
}

// silentServer accepts connections and never answers. The channel closes
// at the first connection.
func silentServer(t *testing.T) (string, <-chan struct{}) {
	t.Helper()
	accepted := make(chan struct{})
	var first sync.Once
	addr := fakeServer(t, func(conn net.Conn) {
		first.Do(func() { close(accepted) })
		// Ends when the API does; how it hangs up does not matter.
		if _, err := io.Copy(io.Discard, conn); err != nil {
			return
		}
	})
	return addr, accepted
}

// fakeRedis answers PING, which is all the API needs to start.
func fakeRedis(t *testing.T) string {
	t.Helper()
	return fakeServer(t, func(conn net.Conn) {
		// A command is "*<count>", then "$<size>" and a value per argument.
		lines := bufio.NewScanner(conn)
		for lines.Scan() {
			count, err := strconv.Atoi(strings.TrimPrefix(lines.Text(), "*"))
			if err != nil {
				return
			}
			var args []string
			for range count {
				lines.Scan()
				lines.Scan()
				args = append(args, lines.Text())
			}
			reply := "-ERR unknown command\r\n"
			if len(args) == 1 && strings.EqualFold(args[0], "ping") {
				reply = "+PONG\r\n"
			}
			if _, err := io.WriteString(conn, reply); err != nil {
				return
			}
		}
	})
}

func receive[T any](t *testing.T, what string, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(testWait):
		t.Fatalf("gave up waiting for %s", what)
		panic("unreachable")
	}
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("gave up waiting until %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitRefused returns once addr refuses new connections.
func waitRefused(t *testing.T, addr string) {
	t.Helper()
	waitUntil(t, addr+" refuses connections", func() bool {
		conn, err := net.DialTimeout("tcp", addr, testWait)
		if err == nil {
			conn.Close()
		}
		return errors.Is(err, syscall.ECONNREFUSED)
	})
}
