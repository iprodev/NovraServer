// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iprodev/novracore/server"
	"github.com/iprodev/novracore/sharelink"
)

func execute(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	status := run(context.Background(), args, &out, &errOut)
	return status, out.String(), errOut.String()
}

func TestKeygenPubkeyLink(t *testing.T) {
	key := filepath.Join(t.TempDir(), "server.key")

	status, pub, stderr := execute("keygen", "-key", key)
	if status != 0 {
		t.Fatalf("keygen: %d %s", status, stderr)
	}
	if info, err := os.Stat(key); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v, mode %v", err, info.Mode())
	}
	if status, _, _ := execute("keygen", "-key", key); status != 1 {
		t.Error("keygen overwrote an existing key")
	}

	if status, again, _ := execute("pubkey", "-key", key); status != 0 || again != pub {
		t.Errorf("pubkey = %q (%d), want %q", again, status, pub)
	}

	// What a link holds is the core's to say and is tested there; that
	// one made here connects is tested with the real client. Here: the
	// command's own part.
	status, plain, stderr := execute("link", "-zone", "t.example.com", "-key", key, "-resolver", "8.8.8.8")
	if status != 0 || !strings.HasPrefix(plain, "novra://") || strings.Count(plain, "\n") != 1 {
		t.Fatalf("link: %d %q %s", status, plain, stderr)
	}
	// The same server by its public key alone gives the same link.
	status, byPublic, stderr := execute("link", "-zone", "t.example.com", "-pubkey", strings.TrimSpace(pub), "-resolver", "8.8.8.8")
	if status != 0 || byPublic != plain {
		t.Errorf("link -pubkey: %d %s\n%q\nwant %q", status, stderr, byPublic, plain)
	}
	// Each thing asked for makes another link.
	seen := map[string]string{plain: "nothing more"}
	for _, more := range [][]string{
		{"-stealth"}, {"-record", "AAAA"}, {"-exit", "socks5"}, {"-name", "Mine"},
		{"-resolver", "tcp://9.9.9.9"}, {"-resolver", "tls://dns.example#9.9.9.9"}, {"-resolver", "https://1.1.1.1"},
	} {
		args := append([]string{"link", "-zone", "t.example.com", "-key", key, "-resolver", "8.8.8.8"}, more...)
		status, link, stderr := execute(args...)
		if status != 0 || !strings.HasPrefix(link, "novra://") {
			t.Errorf("link %v: %d %s", more, status, stderr)
			continue
		}
		if with, same := seen[link]; same {
			t.Errorf("link %v is the link with %s", more, with)
		}
		seen[link] = strings.Join(more, " ")
	}

	if status, _, _ := execute("link", "-zone", "t.example.com", "-key", key, "-resolver", "8.8.8.8", "-record", "null"); status == 0 {
		t.Error("link accepted an unknown record type")
	}
	if status, _, stderr := execute("link", "-zone", "t.example.com", "-key", key, "-pubkey", strings.TrimSpace(pub), "-resolver", "8.8.8.8"); status != 2 {
		t.Errorf("link with -key and -pubkey: status %d, %s", status, stderr)
	}
	// A resolver given by name needs its address.
	status, _, stderr = execute("link", "-zone", "t.example.com", "-key", key, "-resolver", "https://dns.example/dns-query")
	if status != 1 || !strings.Contains(stderr, "needs its IP address") {
		t.Errorf("link with a resolver by name only: status %d, stderr %q", status, stderr)
	}
}

func TestUsageAndValidation(t *testing.T) {
	key := filepath.Join(t.TempDir(), "server.key")
	execute("keygen", "-key", key)
	tests := []struct {
		args   []string
		status int
	}{
		{nil, 2},
		{[]string{"nope"}, 2},
		{[]string{"keygen"}, 2},
		{[]string{"link", "-zone", "t.example.com", "-key", key}, 1}, // no resolver
		{[]string{"run", "-zone", "bad..zone", "-key", key}, 1},
		{[]string{"run", "-zone", "t.example.com", "-key", key, "-mode", "pipe"}, 1}, // no upstream
		{[]string{"run", "-zone", "t.example.com", "-key", key, "-allow-ports", "x"}, 2},
		{[]string{"run", "-zone", "t.example.com", "-key", key, "-config", "x.json"}, 2},
		{[]string{"link", "-zone", "t.example.com", "-key", key, "-resolver", "8.8.8.8", "-protocol", "dnstt"}, 2},
		{[]string{"run", "-config", filepath.Join(t.TempDir(), "none.json")}, 1},
		{[]string{"init"}, 2},
		{[]string{"user"}, 2},
		{[]string{"user", "frobnicate"}, 2},
		{[]string{"version"}, 0},
		{[]string{"help"}, 0},
	}
	for _, tt := range tests {
		if status, _, _ := execute(tt.args...); status != tt.status {
			t.Errorf("novra-server %v: status %d, want %d", tt.args, status, tt.status)
		}
	}
}

// The program says which one it is, and which core it was built on.
func TestVersion(t *testing.T) {
	status, out, _ := execute("version")
	if status != 0 || !strings.HasPrefix(out, "novra-server "+version+" (commit ") || !strings.Contains(out, ", core ") {
		t.Errorf("version: %d %q", status, out)
	}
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

// A configuration made by init, and its users changed in the file where
// no server runs.
func TestInitAndUsersInTheFile(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "etc", "config.json")
	state := filepath.Join(dir, "state.json")
	status, out, stderr := execute("init", "-config", config, "-zone", "t.example.com", "-name", "example.com",
		"-address", "203.0.113.7", "-user", "hemn", "-state", state, "-api", "127.0.0.1:1", "-qr")
	if status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	link := linkIn(t, out)
	if !strings.Contains(out, "▀") {
		t.Error("init -qr printed no QR code")
	}
	for _, f := range []string{"config.json", "server.key", "tls.crt", "tls.key"} {
		info, err := os.Stat(filepath.Join(dir, "etc", f))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, err, info.Mode())
		}
	}
	if status, _, stderr := execute("init", "-config", config, "-zone", "t.example.com"); status != 1 || !strings.Contains(stderr, "does not overwrite") {
		t.Errorf("init again: %d %s", status, stderr)
	}

	// The API named has no server behind it: the file is changed.
	status, out, stderr = execute("user", "add", "ali", "-quota", "50GB", "-days", "30", "-config", config)
	if status != 0 || !strings.Contains(out, "added ali") || !strings.Contains(out, "50.00 GB left") {
		t.Fatalf("user add: %d %s %s", status, out, stderr)
	}
	aliLink := linkIn(t, out)
	if aliLink == link {
		t.Error("two users have one link")
	}
	if status, out, _ := execute("user", "show", "hemn", "-config", config); status != 0 || linkIn(t, out) != link {
		t.Errorf("show hemn: %d\n%s", status, out)
	}
	status, out, _ = execute("user", "list", "-config", config)
	if status != 0 || !strings.Contains(out, "hemn") || !strings.Contains(out, "50.00 GB") {
		t.Errorf("list: %d\n%s", status, out)
	}
	if status, out, _ := execute("user", "set", "ali", "-off", "-config", config); status != 0 || !strings.Contains(out, "(disabled)") {
		t.Errorf("set -off: %d\n%s", status, out)
	}
	status, out, _ = execute("user", "set", "ali", "-new-key", "-expires", "never", "-on", "-config", config)
	if status != 0 || !strings.Contains(out, "(active)") || !strings.Contains(out, "ends:     never") || linkIn(t, out) == aliLink {
		t.Errorf("set -new-key -expires never -on: %d\n%s", status, out)
	}
	if status, _, stderr := execute("user", "set", "ali", "-config", config); status != 2 || !strings.Contains(stderr, "nothing to change") {
		t.Errorf("set with nothing: %d %s", status, stderr)
	}
	if status, _, stderr := execute("user", "add", "bo", "-days", "3", "-expires", "2027-01-01", "-config", config); status != 2 {
		t.Errorf("add with -days and -expires: %d %s", status, stderr)
	}
	if status, _, stderr := execute("user", "add", "ali", "-config", config); status != 1 || !strings.Contains(stderr, "already") {
		t.Errorf("add ali again: %d %s", status, stderr)
	}
	if status, _, _ := execute("user", "del", "ali", "-config", config); status != 0 {
		t.Errorf("del: %d", status)
	}
	if status, _, stderr := execute("user", "show", "ali", "-config", config); status != 1 || !strings.Contains(stderr, "no user") {
		t.Errorf("show a removed user: %d %s", status, stderr)
	}
}

// What is printed for a person to copy or scan is the short link: the same profile, half as
// long. The management API goes on giving the link that every app reads.
func TestTheLinkPrintedIsShort(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	status, out, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-user", "hemn", "-api", "off",
		"-reality-target", "www.example.org", "-cdn-host", "cdn.example.com", "-quic", "-quic-ports", "20000-20010", "-quic-obfs", "-qr")
	if status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	s, err := server.Open(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	given, err := s.UserLink("hemn")
	if err != nil {
		t.Fatal(err)
	}
	short, err := sharelink.Short(given)
	if err != nil {
		t.Fatal(err)
	}
	if len(short) > len(given)*2/3 {
		t.Errorf("%d characters, short %d", len(given), len(short))
	}
	var code strings.Builder
	if err := printQR(&code, short); err != nil {
		t.Fatal(err)
	}
	_, shown, _ := execute("user", "show", "hemn", "-qr", "-config", config)
	for name, out := range map[string]string{"init": out, "user show": shown} {
		if linkIn(t, out) != short {
			t.Errorf("%s printed another link", name)
		}
		if !strings.Contains(out, code.String()) {
			t.Errorf("%s printed another QR code", name)
		}
	}
}

// init makes the ways of phase 2 too: reality beside TLS on another port,
// a CDN's way with a path of its own, QUIC with ports and a password.
func TestInitEveryWay(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	status, out, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-user", "hemn", "-api", "off",
		"-reality-target", "www.example.org", "-cdn-host", "cdn.example.com", "-quic", "-quic-ports", "20000-20010", "-quic-obfs")
	if status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	f, err := server.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, in := range f.Inbounds {
		types = append(types, in.Type)
	}
	if strings.Join(types, " ") != "tls reality cdn quic" {
		t.Fatalf("the ways: %v", types)
	}
	r, c, q := f.Inbounds[1], f.Inbounds[2], f.Inbounds[3]
	if r.Listen != ":8443" || r.Address != "203.0.113.7:8443" || r.Target != "www.example.org:443" {
		t.Errorf("reality: %+v", r)
	}
	if c.Host != "cdn.example.com" || len(c.Path) != 17 || c.Certificate != "" {
		t.Errorf("cdn: %+v", c)
	}
	if q.Address != "203.0.113.7:443" || q.Ports != "20000-20010" || len(q.Obfs) != 32 {
		t.Errorf("quic: %+v", q)
	}
	linkIn(t, out)
	key, err := server.ReadKey(filepath.Join(dir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := server.PublicKey(key)
	u, _ := f.User("hemn")
	p, err := server.UserProfile(f, pub, nil, nil, &u)
	// Each way over TLS in its forms: the handshake whole, in pieces,
	// and in tiny pieces over the name; the CDN's also behind another name and
	// with an urgent byte (core v0.83.0), and in two pieces (core v0.86.0), and so
	// the TLS way (core v0.87.0), which, known by its address and no name, has none
	// that is about one. And the QUIC way also in the form that begins with what is
	// written for a network (core v0.98.0), which the server gives it by itself.
	var ways []string
	for _, c := range p.Chains {
		ways = append(ways, c.Stages())
	}
	want := "tls:whole tls:split tls:records tls:pieces reality:whole reality:pieces reality:sni " +
		"cdn:whole cdn:decoy cdn:oob cdn:split cdn:disorder cdn:records cdn:pieces cdn:sni quic quic:own"
	for i, w := range strings.Fields(want) {
		if err != nil || len(ways) != len(strings.Fields(want)) || ways[i] != "relay > "+w+" > direct" {
			t.Fatalf("the link's ways: %q, %v", ways, err)
		}
	}

	// Reality alone takes port 443.
	alone := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", alone, "-address", "203.0.113.7", "-no-tls", "-api", "off",
		"-reality-target", "www.example.org:443"); status != 0 {
		t.Fatalf("init reality alone: %d %s", status, stderr)
	}
	f, _ = server.ReadFile(alone)
	if len(f.Inbounds) != 1 || f.Inbounds[0].Listen != ":443" {
		t.Errorf("reality alone: %+v", f.Inbounds)
	}
	for name, args := range map[string][]string{
		"no way":            {"-no-tls", "-address", "203.0.113.7"},
		"quic, nowhere":     {"-quic"},
		"reality, IP site":  {"-address", "203.0.113.7", "-reality-target", "192.0.2.1:443"},
		"cdn, no host name": {"-cdn-host", "192.0.2.1"},
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if status, _, _ := execute(append([]string{"init", "-config", path, "-api", "off"}, args...)...); status == 0 {
			t.Errorf("%s: init took it", name)
		}
	}
}

// panel lets a panel manage the server: the API on every address, over
// HTTPS, and a line the panel reads; the running server answers as the
// line says, users are changed through it, and -off takes it back.
func TestPanel(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-tls-listen", "127.0.0.1:0",
		"-user", "hemn", "-state", filepath.Join(dir, "state.json"), "-api", "127.0.0.1:"+port); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	status, out, stderr := execute("panel", "-config", config)
	if status != 0 || !strings.Contains(stderr, "Restart the server") {
		t.Fatalf("panel: %d %s %s", status, out, stderr)
	}
	u, err := url.Parse(strings.TrimSpace(out))
	if err != nil || u.Scheme != PanelScheme || u.Host != "203.0.113.7:"+port {
		t.Fatalf("the line: %q %v", out, err)
	}
	token, pin := u.Query().Get("token"), u.Query().Get("pin")
	f, err := server.ReadFile(config)
	if err != nil || !f.API.TLS || f.API.Listen != ":"+port || f.API.Token != token || len(pin) != 64 {
		t.Fatalf("the file: %+v %v", f.API, err)
	}
	for _, name := range []string{server.APICertFile, server.APIKeyFile} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", name, err)
		}
	}

	s, err := server.Open(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() { cancel(); <-done }()
	c := &apiClient{base: "https://127.0.0.1:" + port, token: token, http: pinnedClient(pin, 5*time.Second)}
	var st server.StatusView
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if err = c.do(context.Background(), http.MethodGet, "/api/status", nil, &st); err == nil || time.Now().After(deadline) {
			break
		}
	}
	if err != nil || st.Users != 1 || st.Since.IsZero() {
		t.Fatalf("the API as the panel reaches it: %+v %v", st, err)
	}
	if err := (&apiClient{base: c.base, token: token, http: pinnedClient(strings.Repeat("ab", 32), 5*time.Second)}).do(context.Background(), http.MethodGet, "/api/status", nil, nil); err == nil {
		t.Error("another pin was let in")
	}
	// Run again, nothing changes and the server is found to answer.
	if status, again, stderr := execute("panel", "-config", config); status != 0 || again != out || stderr != "" {
		t.Errorf("panel again: %d %q %q", status, again, stderr)
	}
	// The user command goes through the API over HTTPS: the running
	// server knows the new user at once.
	if status, out, stderr := execute("user", "add", "ali", "-config", config); status != 0 || !strings.Contains(out, "added ali") {
		t.Fatalf("user add: %d %s %s", status, out, stderr)
	}
	if err := c.do(context.Background(), http.MethodGet, "/api/status", nil, &st); err != nil || st.Users != 2 {
		t.Errorf("after user add: %+v %v", st, err)
	}

	if status, out, _ := execute("panel", "-config", config, "-off"); status != 0 || !strings.Contains(out, "loopback") {
		t.Errorf("panel -off: %d %s", status, out)
	}
	if f, err := server.ReadFile(config); err != nil || f.API.TLS || f.API.Listen != "127.0.0.1:"+port || f.API.Token == token {
		t.Errorf("after -off: %+v %v", f.API, err)
	}
	if status, _, stderr := execute("panel", "-config", config, "-listen", "nope"); status != 2 {
		t.Errorf("a bad -listen: %d %s", status, stderr)
	}
}

func TestAPIAddress(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-tls-listen", "127.0.0.1:0",
		"-user", "hemn", "-state", filepath.Join(dir, "state.json"), "-api", "127.0.0.1:8090"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	if status, out, _ := execute("api", "-config", config); status != 0 || strings.TrimSpace(out) != "127.0.0.1:8090" {
		t.Fatalf("api: %d %q", status, out)
	}
	status, out, stderr := execute("api", "-config", config, "-listen", "127.0.0.1:8091")
	if status != 0 || strings.TrimSpace(out) != "127.0.0.1:8091" || !strings.Contains(stderr, "Restart the server") {
		t.Fatalf("api -listen: %d %q %q", status, out, stderr)
	}
	if f, err := server.ReadFile(config); err != nil || f.API.Listen != "127.0.0.1:8091" {
		t.Fatalf("the file: %+v %v", f.API, err)
	}
	for _, bad := range []string{"0.0.0.0:8091", "8091", "127.0.0.1:0", "127.0.0.1:99999"} {
		if status, _, _ := execute("api", "-config", config, "-listen", bad); status != 2 {
			t.Errorf("-listen %s: %d", bad, status)
		}
	}
}

// Your own certificate is copied beside the configuration and put in the
// ways that take one; files that are not a certificate and its key are
// refused.
func TestOwnCertificateFiles(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "etc", "config.json")
	if status, _, stderr := execute("init", "-config", config, "-user", "hemn", "-address", "203.0.113.9", "-tls-listen", ":8443"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	// A certificate of someone's own, for a name, made elsewhere: the
	// server's own key and certificate files serve as one.
	elsewhere := filepath.Join(dir, "etc", "tls.crt")
	key := filepath.Join(dir, "etc", "tls.key")
	if _, err := os.Stat(elsewhere); err != nil {
		t.Skipf("init made no certificate of its own to try with: %v", err)
	}
	status, out, stderr := execute("cert", "files", elsewhere, key, "-use", "tls", "-config", config)
	if status != 0 || !strings.Contains(out, "a copy: give the files again") || !strings.Contains(out, "Used for: tls.") {
		t.Fatalf("cert files: %d %s %s", status, out, stderr)
	}
	f, err := server.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(dir, "etc", server.CertsDir, "own", "cert.pem")
	if f.Inbounds[0].Certificate != own {
		t.Errorf("the TLS way's certificate is %q, not %q", f.Inbounds[0].Certificate, own)
	}
	if info, err := os.Stat(own); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the copy: %v", err)
	}
	if status, out, _ := execute("cert", "list", "-config", config); status != 0 || !strings.Contains(out, "No certificates from Let's Encrypt") {
		t.Errorf("your own certificate is not one from Let's Encrypt to renew: %d %s", status, out)
	}
	if status, _, stderr := execute("cert", "files", elsewhere, config, "-config", config); status != 1 || !strings.Contains(stderr, "not a certificate and its key") {
		t.Errorf("a file that is not a key: %d %s", status, stderr)
	}
	if status, _, _ := execute("cert", "files", elsewhere, "-config", config); status != 2 {
		t.Error("cert files with one file")
	}
}

// What would change the machine is refused before it is done, where it is
// not right.
func TestServiceCommands(t *testing.T) {
	if status, _, stderr := execute("update", "latest-please"); status != 2 || !strings.Contains(stderr, "v0.30.0") {
		t.Errorf("update with a word: %d %s", status, stderr)
	}
	if status, _, _ := execute("update", "v1.2.3", "v1.2.4"); status != 2 {
		t.Error("update with two releases")
	}
	if status, _, stderr := execute("uninstall"); status != 2 || !strings.Contains(stderr, "-yes") {
		t.Errorf("uninstall without a terminal or -yes: %d %s", status, stderr)
	}
	if status, _, _ := execute("restart", "now"); status != 2 {
		t.Error("restart with an argument")
	}
	if got := installerURL("v0.30.0"); got != "https://github.com/iprodev/NovraServer/releases/download/v0.30.0/install.sh" {
		t.Errorf("the installer of v0.30.0 is at %s", got)
	}
	if installerURL("") != installURL {
		t.Error("the latest installer")
	}
}
