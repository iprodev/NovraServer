// SPDX-License-Identifier: AGPL-3.0-or-later

// Package e2e runs the server as its operator does, and the real client
// against it.
package e2e

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const core = "github.com/iprodev/novracore"

// output is what a program wrote, readable while it still writes.
type output struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

// freePort returns a port that is free on loopback for both UDP and TCP,
// as a server that answers DNS needs it.
func freePort(t *testing.T) int {
	t.Helper()
	for range 20 {
		udp, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := udp.LocalAddr().(*net.UDPAddr).Port
		tcp, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		udp.Close()
		if err == nil {
			tcp.Close()
			return port
		}
	}
	t.Fatal("no port free for both UDP and TCP")
	return 0
}

// bench is where a test builds and runs the programs.
type bench struct {
	t   *testing.T
	dir string
}

func newBench(t *testing.T) *bench {
	return &bench{t: t, dir: t.TempDir()}
}

func (b *bench) command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "GOBIN="+b.dir, "GOFLAGS=")
	return cmd
}

// run runs a program to its end, and gives what it printed and what it
// complained of.
func (b *bench) run(cmd *exec.Cmd) (stdout, stderr string, err error) {
	var complaints bytes.Buffer
	cmd.Stderr = &complaints
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), complaints.String(), err
}

// must runs a program that has to succeed, and gives what it printed.
func (b *bench) must(what string, cmd *exec.Cmd) string {
	b.t.Helper()
	out, complaints, err := b.run(cmd)
	if err != nil {
		b.t.Fatalf("%s: %v\n%s\n%s", what, err, out, complaints)
	}
	return out
}

// start runs a program until the test ends, and shows what it wrote if
// the test fails.
func (b *bench) start(what string, cmd *exec.Cmd) (stop func()) {
	b.t.Helper()
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		b.t.Fatalf("%s: %v", what, err)
	}
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cmd.Process.Kill()
			cmd.Wait()
		})
	}
	b.t.Cleanup(func() {
		stop()
		if b.t.Failed() {
			b.t.Logf("%s:\n%s", what, out.String())
		}
	})
	return stop
}

// programs builds the two programs as people run them: novra-server from
// this repository, and the client novra of the core this server is built
// on. A server and the client of the core it was built on have to get
// along, so each has to say it is of that core.
func (b *bench) programs() (server, novra string) {
	b.t.Helper()
	server = filepath.Join(b.dir, "novra-server")
	// The repository's own state is not stamped into it: where the test
	// runs as another user than the files' owner, git refuses to say it.
	b.must("building novra-server", b.command("go", "build", "-buildvcs=false", "-o", server, "github.com/iprodev/novraserver/cmd/novra-server"))
	version := b.must("the core's version", b.command("go", "list", "-m", "-f", "{{.Version}}", core))
	b.must("building the client novra of the core "+version, b.command("go", "install", core+"/cmd/novra@"+version))
	novra = filepath.Join(b.dir, "novra")
	is, client := b.must("version", b.command(server, "version")), b.must("version", b.command(novra, "version"))
	b.t.Logf("%s; the client: %s", is, client)
	if !strings.Contains(is, "core "+version+")") || client != "novra "+version {
		b.t.Errorf("the core in go.mod is %s", version)
	}
	return server, novra
}

// destinations are what a test downloads through the tunnel: one place
// the server is told to allow, and a second, on another port, that it is
// not.
type destinations struct {
	blob          []byte
	origin, other *httptest.Server
}

func newDestinations(t *testing.T) *destinations {
	d := &destinations{blob: bytes.Repeat([]byte("Novra carries this through DNS. "), 4096)} // 128 KiB
	serve := func() *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(d.blob) }))
		t.Cleanup(s.Close)
		return s
	}
	d.origin, d.other = serve(), serve()
	return d
}

// addr is the allowed destination as host:port, and port its port: what
// the server is given with -allow-ports.
func (d *destinations) addr() string { return strings.TrimPrefix(d.origin.URL, "http://") }

func (d *destinations) port() string {
	_, port, _ := net.SplitHostPort(d.addr())
	return port
}

// connect is the client's side: the link kept as a profile, a proxy on a
// port of its own, the test's destination as the sign that the tunnel
// carries, and `novra connect`. It gives what fetches through the proxy,
// and what ends the client.
func (b *bench) connect(novra, link string, d *destinations) (fetch func(target string) ([]byte, error), stop func()) {
	b.t.Helper()
	store, err := os.MkdirTemp(b.dir, "store")
	if err != nil {
		b.t.Fatal(err)
	}
	proxy := "127.0.0.1:" + strconv.Itoa(freePort(b.t))
	id := b.must("profile add", b.command(novra, "profile", "add", "-dir", store, link))
	b.must("settings", b.command(novra, "settings", "set", "-dir", store, "socks5.listen", proxy))
	b.must("settings", b.command(novra, "settings", "set", "-dir", store, "health.targets", d.addr()))
	stop = b.start("novra connect", exec.Command(novra, "connect", "-dir", store, id))

	through := &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(&url.URL{Scheme: "socks5", Host: proxy}),
			DisableKeepAlives: true,
		},
	}
	return func(target string) ([]byte, error) {
		resp, err := through.Get(target)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		return io.ReadAll(resp.Body)
	}, stop
}

// carries downloads through a tunnel that has just been asked for, and
// sees that what the server was told to refuse is refused.
func (d *destinations) carries(t *testing.T, fetch func(target string) ([]byte, error)) {
	t.Helper()
	// Connecting takes a moment; until then the proxy is not there.
	var got []byte
	var err error
	began := time.Now()
	for deadline := began.Add(60 * time.Second); ; {
		if got, err = fetch(d.origin.URL); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("nothing came through the tunnel: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if sha256.Sum256(got) != sha256.Sum256(d.blob) {
		t.Fatalf("what came through the tunnel is not what was sent: %d bytes of %d", len(got), len(d.blob))
	}
	t.Logf("%d KiB through the tunnel, %v after starting", len(got)>>10, time.Since(began).Round(time.Millisecond))

	// The port the server was not told to allow.
	if got, err := fetch(d.other.URL); err == nil {
		t.Errorf("a port the server does not allow answered %d bytes", len(got))
	} else {
		t.Logf("a port the server does not allow: %v", err)
	}
	// And the allowed one still answers after that.
	if got, err := fetch(d.origin.URL); err != nil || len(got) != len(d.blob) {
		t.Errorf("after a refusal: %d bytes, %v", len(got), err)
	}
}

// The two programs as people run them: a key is made, the server is
// started, a link is made with it, and the client connects with that
// link; then a download goes through the tunnel, and what the server was
// told to refuse is refused.
func TestWithTheRealClient(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two programs and runs them")
	}
	b := newBench(t)
	server, novra := b.programs()
	d := newDestinations(t)

	// The server: its key, itself, and the link for its clients. It may
	// connect to this machine, where the test's destinations are, and
	// only to the port of one of them.
	key := filepath.Join(b.dir, "server.key")
	b.must("keygen", b.command(server, "keygen", "-key", key))
	dns := "127.0.0.1:" + strconv.Itoa(freePort(t))
	b.start("novra-server", exec.Command(server, "run", "-zone", "t.example", "-key", key,
		"-listen", dns, "-allow-private", "-allow-ports", d.port()))
	link := b.must("link", b.command(server, "link", "-zone", "t.example", "-key", key, "-resolver", dns, "-name", "Test"))

	fetch, _ := b.connect(novra, link, d)
	d.carries(t, fetch)
}
