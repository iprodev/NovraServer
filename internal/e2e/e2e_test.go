// SPDX-License-Identifier: AGPL-3.0-or-later

// Package e2e runs the server as its operator does, and the real client
// against it.
package e2e

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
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
	// last is what the program started last says.
	last *output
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
	b.last = out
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
	slowOnce      sync.Once
	slow          []byte // at /slow, a chunk at a time
	origin, other *httptest.Server
	// toTheEnd answers once the request has ended, as a program does
	// that reads to the end of it; it is allowed too.
	toTheEnd string
}

func newDestinations(t *testing.T) *destinations {
	d := &destinations{blob: bytes.Repeat([]byte("Novra carries this through DNS. "), 4096)} // 128 KiB
	serve := func() *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/slow" {
				d.slowly(w)
				return
			}
			w.Write(d.blob)
		}))
		t.Cleanup(s.Close)
		return s
	}
	d.origin, d.other = serve(), serve()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(time.Minute))
				if request, err := io.ReadAll(conn); err == nil {
					fmt.Fprintf(conn, "%d bytes, to the end", len(request))
				}
			}()
		}
	}()
	d.toTheEnd = ln.Addr().String()
	return d
}

// addr is the allowed destination as host:port, and ports the ports of
// the allowed ones: what the server is given with -allow-ports.
// slowBody is what /slow serves: 12 MiB that take some seconds to come,
// for what has to happen while a download goes on.
func (d *destinations) slowBody() []byte {
	d.slowOnce.Do(func() {
		d.slow = make([]byte, 12<<20)
		rand.Read(d.slow)
	})
	return d.slow
}

func (d *destinations) slowly(w http.ResponseWriter) {
	body := d.slowBody()
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	for p := body; len(p) > 0; {
		n := min(len(p), 64<<10)
		if _, err := w.Write(p[:n]); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		p = p[n:]
		time.Sleep(40 * time.Millisecond)
	}
}

func (d *destinations) addr() string { return strings.TrimPrefix(d.origin.URL, "http://") }

func (d *destinations) ports() string {
	_, port, _ := net.SplitHostPort(d.addr())
	_, end, _ := net.SplitHostPort(d.toTheEnd)
	return port + "," + end
}

// connect is the client's side: the link kept as a profile, a proxy on a
// port of its own, the test's destination as the sign that the tunnel
// carries, and `novra connect`. It gives what fetches through the proxy,
// the proxy, and what ends the client.
func (b *bench) connect(novra, link string, d *destinations) (fetch func(target string) ([]byte, error), proxy string, stop func()) {
	b.t.Helper()
	store, err := os.MkdirTemp(b.dir, "store")
	if err != nil {
		b.t.Fatal(err)
	}
	proxy = "127.0.0.1:" + strconv.Itoa(freePort(b.t))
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
	}, proxy, stop
}

// carries downloads through a tunnel that has just been asked for, sees
// that what the server was told to refuse is refused, and that a request
// whose end is waited for gets its answer: the end of sending goes through.
func (d *destinations) carries(t *testing.T, fetch func(target string) ([]byte, error), proxy string) {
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

	// A request, and the end of it.
	conn, err := net.DialTimeout("tcp", proxy, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	if err := socks5Connect(conn, d.toTheEnd); err != nil {
		t.Fatalf("through the proxy to %s: %v", d.toTheEnd, err)
	}
	conn.Write(bytes.Repeat([]byte("r"), 1000))
	conn.(*net.TCPConn).CloseWrite()
	if got, err := io.ReadAll(conn); string(got) != "1000 bytes, to the end" || err != nil {
		t.Errorf("a destination that answers at the end of the request: %q, %v", got, err)
	}
}

// socks5Connect asks a SOCKS5 proxy, with no password, for a connection to
// an IPv4 address.
func socks5Connect(conn net.Conn, to string) error {
	addr, err := netip.ParseAddrPort(to)
	if err != nil {
		return err
	}
	ip := addr.Addr().As4()
	request := append([]byte{5, 1, 0, 5, 1, 0, 1}, ip[:]...)
	request = append(request, byte(addr.Port()>>8), byte(addr.Port()))
	if _, err := conn.Write(request); err != nil {
		return err
	}
	reply := make([]byte, 2+10)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return err
	}
	if reply[0] != 5 || reply[1] != 0 || reply[3] != 0 {
		return fmt.Errorf("the proxy answered %v", reply)
	}
	return nil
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
		"-listen", dns, "-allow-private", "-allow-ports", d.ports()))
	link := b.must("link", b.command(server, "link", "-zone", "t.example", "-key", key, "-resolver", dns, "-name", "Test"))

	fetch, proxy, _ := b.connect(novra, link, d)
	d.carries(t, fetch, proxy)
}

// The same, with a link whose tunnel's answers come in A records: what
// gets through where only addresses do.
func TestARecordsWithTheRealClient(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two programs and runs them")
	}
	b := newBench(t)
	server, novra := b.programs()
	d := newDestinations(t)
	key := filepath.Join(b.dir, "server.key")
	b.must("keygen", b.command(server, "keygen", "-key", key))
	dns := "127.0.0.1:" + strconv.Itoa(freePort(t))
	b.start("novra-server", exec.Command(server, "run", "-zone", "t.example", "-key", key,
		"-listen", dns, "-allow-private", "-allow-ports", d.ports()))
	link := b.must("link", b.command(server, "link", "-zone", "t.example", "-key", key, "-resolver", dns, "-name", "Test", "-record", "a"))

	fetch, proxy, _ := b.connect(novra, link, d)
	d.carries(t, fetch, proxy)
}

// linkIn returns the link a user command printed.
func linkIn(t *testing.T, out string) string {
	t.Helper()
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if l == "link:" && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "novra://") {
			return lines[i+1]
		}
	}
	t.Fatalf("no link in\n%s", out)
	return ""
}

// A server as it is set up now: init writes its file with a way in over
// TLS and one over DNS and a first user, run serves it, and the real client
// connects with the user's link, over TLS first. The user commands then go
// through the running server's API: what the user used shows, and a user
// turned off is turned away with the reason.
func TestUsersWithTheRealClient(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two programs and runs them")
	}
	b := newBench(t)
	server, novra := b.programs()
	d := newDestinations(t)

	config := filepath.Join(b.dir, "etc", "config.json")
	tlsAddr := "127.0.0.1:" + strconv.Itoa(freePort(t))
	dns := "127.0.0.1:" + strconv.Itoa(freePort(t))
	api := "127.0.0.1:" + strconv.Itoa(freePort(t))
	out := b.must("init", b.command(server, "init", "-config", config,
		"-name", "novra.test", "-address", tlsAddr, "-tls-listen", tlsAddr,
		"-zone", "t.example", "-dns-listen", dns, "-resolver", dns,
		"-api", api, "-state", filepath.Join(b.dir, "state.json"),
		"-allow-private", "-allow-ports", d.ports(), "-user", "hemn"))
	link := linkIn(t, out)
	b.start("novra-server", exec.Command(server, "run", "-config", config))

	fetch, proxy, stop := b.connect(novra, link, d)
	d.carries(t, fetch, proxy)
	stop()

	list := b.must("user list", b.command(server, "user", "list", "-config", config))
	t.Logf("user list:\n%s", list)
	if !strings.Contains(list, "hemn") || strings.Contains(list, "hemn  0 B") {
		t.Errorf("what hemn used does not show:\n%s", list)
	}

	// A user added through the running server, then turned off: the
	// client is told why, and does not keep trying.
	out = b.must("user add", b.command(server, "user", "add", "ali", "-quota", "1GB", "-config", config))
	aliLink := linkIn(t, out)
	b.must("user set", b.command(server, "user", "set", "ali", "-off", "-config", config))
	store, err := os.MkdirTemp(b.dir, "store")
	if err != nil {
		t.Fatal(err)
	}
	id := b.must("profile add", b.command(novra, "profile", "add", "-dir", store, aliLink))
	b.must("settings", b.command(novra, "settings", "set", "-dir", store, "socks5.listen", "127.0.0.1:"+strconv.Itoa(freePort(t))))
	cmd := b.command(novra, "connect", "-dir", store, id)
	done := make(chan struct{})
	var said []byte
	go func() { said, _ = cmd.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		cmd.Process.Kill()
		<-done
		t.Fatalf("a user turned off was still trying after a minute:\n%s", said)
	}
	if !strings.Contains(string(said), "turned off") {
		t.Errorf("a user turned off was not told so:\n%s", said)
	}
}
