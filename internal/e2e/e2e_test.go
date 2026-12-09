// SPDX-License-Identifier: AGPL-3.0-or-later

// Package e2e runs the server as its operator does, and the real client
// against it.
package e2e

import (
	"bytes"
	"context"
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

// The two programs as people run them: novra-server built from this
// repository, and the client novra of the core this server is built on. A
// key is made, the server is started, a link is made with it, and the
// client connects with that link; then a download goes through the tunnel,
// and what the server was told to refuse is refused.
func TestWithTheRealClient(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two programs and runs them")
	}
	dir := t.TempDir()
	command := func(name string, args ...string) *exec.Cmd {
		cmd := exec.Command(name, args...)
		cmd.Env = append(os.Environ(), "GOBIN="+dir, "GOFLAGS=")
		return cmd
	}
	must := func(what string, cmd *exec.Cmd) string {
		t.Helper()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v\n%s%s", what, err, out, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}

	server := filepath.Join(dir, "novra-server")
	must("building novra-server", command("go", "build", "-o", server, "github.com/iprodev/novraserver/cmd/novra-server"))
	// The client is the core's, at the version this module names: a
	// server and the client of the core it was built on have to get along.
	version := must("the core's version", command("go", "list", "-m", "-f", "{{.Version}}", core))
	must("building the client novra of the core "+version, command("go", "install", core+"/cmd/novra@"+version))
	novra := filepath.Join(dir, "novra")
	// Each says which core it is, and it is the same one.
	is, client := must("version", command(server, "version")), must("version", command(novra, "version"))
	t.Logf("%s; the client: %s", is, client)
	if !strings.Contains(is, "core "+version+")") || client != "novra "+version {
		t.Errorf("the core in go.mod is %s", version)
	}

	// What is downloaded, and a second destination that will be refused.
	blob := bytes.Repeat([]byte("Novra carries this through DNS. "), 4096) // 128 KiB
	serve := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(blob) }))
	}
	origin, other := serve(), serve()
	defer origin.Close()
	defer other.Close()
	originAddr := strings.TrimPrefix(origin.URL, "http://")
	_, originPort, _ := net.SplitHostPort(originAddr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := func(what string, cmd *exec.Cmd) {
		t.Helper()
		out := &output{}
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		t.Cleanup(func() {
			cmd.Process.Kill()
			cmd.Wait()
			if t.Failed() {
				t.Logf("%s:\n%s", what, out.String())
			}
		})
	}

	// The server: its key, itself, and the link for its clients. It may
	// connect to this machine, where the test's destinations are, and
	// only to the port of one of them.
	key := filepath.Join(dir, "server.key")
	must("keygen", command(server, "keygen", "-key", key))
	dns := "127.0.0.1:" + strconv.Itoa(freePort(t))
	start("novra-server", exec.CommandContext(ctx, server, "run", "-zone", "t.example", "-key", key,
		"-listen", dns, "-allow-private", "-allow-ports", originPort))
	link := must("link", command(server, "link", "-zone", "t.example", "-key", key, "-resolver", dns, "-name", "Test"))

	// The client: the link kept as a profile, a proxy on a port of its
	// own, and the test's destination as the sign that the tunnel carries.
	store := filepath.Join(dir, "store")
	proxy := "127.0.0.1:" + strconv.Itoa(freePort(t))
	id := must("profile add", command(novra, "profile", "add", "-dir", store, link))
	must("settings", command(novra, "settings", "set", "-dir", store, "socks5.listen", proxy))
	must("settings", command(novra, "settings", "set", "-dir", store, "health.targets", originAddr))
	start("novra connect", exec.CommandContext(ctx, novra, "connect", "-dir", store, id))

	through := &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(&url.URL{Scheme: "socks5", Host: proxy}),
			DisableKeepAlives: true,
		},
	}
	fetch := func(target string) ([]byte, error) {
		resp, err := through.Get(target)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		return io.ReadAll(resp.Body)
	}

	// Connecting takes a moment; until then the proxy is not there.
	var got []byte
	var err error
	began := time.Now()
	for deadline := began.Add(60 * time.Second); ; {
		if got, err = fetch(origin.URL); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("nothing came through the tunnel: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if sha256.Sum256(got) != sha256.Sum256(blob) {
		t.Fatalf("what came through the tunnel is not what was sent: %d bytes of %d", len(got), len(blob))
	}
	t.Logf("%d KiB through the tunnel, %v after starting", len(got)>>10, time.Since(began).Round(time.Millisecond))

	// The port the server was not told to allow.
	if got, err := fetch(other.URL); err == nil {
		t.Errorf("a port the server does not allow answered %d bytes", len(got))
	} else {
		t.Logf("a port the server does not allow: %v", err)
	}
	// And the allowed one still answers after that.
	if got, err := fetch(origin.URL); err != nil || len(got) != len(blob) {
		t.Errorf("after a refusal: %d bytes, %v", len(got), err)
	}
}
