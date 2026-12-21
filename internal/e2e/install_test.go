// SPDX-License-Identifier: AGPL-3.0-or-later

package e2e

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What the installer makes, and where.
const (
	installedProgram = "/usr/local/bin/novra-server"
	installedDir     = "/etc/novra-server"
	installedKey     = installedDir + "/server.key"
	installedConfig  = installedDir + "/config.json"
	installedState   = "/var/lib/novra-server"
	installedUnit    = "/etc/systemd/system/novra-server.service"
	installedService = "novra-server"
	installedUser    = "novra-server"
)

// installer is the script, as a path that holds wherever a test runs it
// from.
func installer(t *testing.T) string {
	t.Helper()
	script, err := filepath.Abs("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(script); err != nil {
		t.Fatal(err)
	}
	return script
}

// shells are the shells of this machine the installer has to run under:
// it is written for any of them, and people pipe it into `sh`, which is a
// different program from one system to the next.
func shells(t *testing.T) [][]string {
	t.Helper()
	var found [][]string
	for _, shell := range [][]string{{"sh"}, {"dash"}, {"bash"}, {"busybox", "sh"}} {
		if _, err := exec.LookPath(shell[0]); err == nil {
			found = append(found, shell)
		}
	}
	if len(found) == 0 {
		t.Skip("there is no shell here")
	}
	return found
}

// What is wrong with a command line is said before anything is looked at
// or touched, whoever runs it and on whatever machine.
func TestInstallerSaysWhatIsWrong(t *testing.T) {
	script := installer(t)
	for _, shell := range shells(t) {
		for _, c := range []struct {
			args []string
			says string
		}{
			{[]string{"-no-tls"}, "with -no-tls a server needs another way in: -zone, -reality, -cdn, -quic, -xhttp, -ssh or -webrtc"},
			{[]string{"-acme", "-le", "-name", "example.com"}, "-acme or -le, not both"},
			{[]string{"-webroot", "/var/www/html"}, "-webroot and -email go with -le"},
			{[]string{"-le", "-email", "a b@c"}, "the email may hold only"},
			{[]string{"-quic-ports", "20000"}, "-quic-ports needs a range of ports"},
			{[]string{"-quic-ports", "20000-20100-20200"}, "-quic-ports needs a range of ports"},
			{[]string{"-reality", "www.example.org:443 reboot"}, "the real site may hold only"},
			{[]string{"-cdn", "$(reboot)"}, "the CDN's name may hold only"},
			{[]string{"-zone"}, "-zone needs a value"},
			{[]string{"-acme"}, "-acme needs -name"},
			{[]string{"-no-tls", "-zone", "t.example.com", "-name", "example.com"}, "which -no-tls leaves out"},
			{[]string{"-nonsense"}, "there is no option -nonsense"},
			{[]string{"v1.x"}, "a release is named like v0.30.0"},
			{[]string{"-cert-file", "/etc/fullchain.pem"}, "-cert-file and -cert-key go together"},
			{[]string{"-cert-file", "a.pem", "-cert-key", "b.pem", "-le"}, "one certificate: -le, -acme or -cert-file"},
			{[]string{"-cert-file", "a b.pem", "-cert-key", "b.pem"}, "the certificate's file may hold only"},
			{[]string{"-zone", "t.example.com", "--", "-protocol", "dnstt"}, "-protocol is no more"},
			{[]string{"-name", "example.com reboot"}, "the name may hold only"},
			{[]string{"-user", "$(reboot)"}, "the user may hold only"},
			{[]string{"-tls-listen", "`reboot`:443"}, "the address to listen on for TLS may hold only"},
			{[]string{"-zone", "t.example.com", "-purge"}, "-purge goes with -uninstall"},
			{[]string{"-bare", "-zone", "t.example.com"}, "-bare makes a server with no way in"},
			{[]string{"-bare", "-quic"}, "-bare makes a server with no way in"},
			{[]string{"-bare", "-user", "bob"}, "-bare makes a server with no user"},
			{[]string{"-bare", "-purge"}, "-purge goes with -uninstall"},
			{[]string{"-bare", "-panel", "99999"}, "-panel needs a TCP port"},
			{[]string{"-join", "http://203.0.113.5/join/x"}, "-join takes the address the panel's Add server gives"},
			{[]string{"-join", "https://203.0.113.5/x"}, "-join takes the address the panel's Add server gives"},
			{[]string{"-join", "https://203.0.113.5/join/x;reboot"}, "has something that is not in such an address"},
			{[]string{"-join", "https://203.0.113.5/join/x", "-bare"}, "-join sets the server up with its ways"},
			{[]string{"-join", "https://203.0.113.5/join/x", "-user", "bob"}, "-join makes no user here"},
			// Nothing that a shell or systemd would read as more than
			// a word gets as far as the service's command line.
			{[]string{"-zone", "t.example.com reboot"}, "the zone may hold only"},
			{[]string{"-zone", "t.example.com;reboot"}, "the zone may hold only"},
			{[]string{"-zone", "t.example.com\nExecStartPre=/sbin/reboot"}, "the zone may hold only"},
			{[]string{"-zone", "t.example.com", "-listen", "$(reboot):53"}, "the address to listen on may hold only"},
			{[]string{"-zone", "t.example.com", "-version", "v1.0.0/../x y"}, "the version may hold only"},
			{[]string{"-zone", "t.example.com", "-resolver", "8.8.8.8 -name x"}, "a resolver may hold only"},
			{[]string{"-zone", "t.example.com", "--", "-upstream", "$(reboot)"}, "what follows -- may hold only"},
			{[]string{"-zone", "t.example.com", "--", "-upstream", "%h:1080"}, "what follows -- may hold only"},
			{[]string{"-zone", "t.example.com", "--", "-allow-ports", "80 443"}, "what follows -- may hold only"},
			{[]string{"-zone", "t.example.com", "--", "-upstream", `"x"`}, "what follows -- may hold only"},
			{[]string{"-zone", "t.example.com", "--", "-upstream", `a\b`}, "what follows -- may hold only"},
		} {
			cmd := exec.Command(shell[0], append(append(shell[1:], script), c.args...)...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
				t.Errorf("%s %q: %v, not exit status 1", shell, c.args, err)
			}
			if stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "install: ") || !strings.Contains(stderr.String(), c.says) {
				t.Errorf("%s %q: wrote %q and complained %q; it should say: %s", shell, c.args, stdout.String(), stderr.String(), c.says)
			}
		}

		out, err := exec.Command(shell[0], append(shell[1:], script, "-help")...).Output()
		if err != nil || !strings.HasPrefix(string(out), "usage: install.sh [vX.Y.Z] [options]") || !strings.Contains(string(out), "-uninstall") {
			t.Errorf("%s -help: %v\n%s", shell, err, out)
		}
	}
}

// People pipe the installer from a download into a shell. If the download
// stops halfway, what has arrived must do nothing: up to its last line the
// script only names things and defines functions, and the last line starts
// them.
func TestInstallerCutShortDoesNothing(t *testing.T) {
	script := installer(t)
	whole, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(whole, []byte("#!/bin/sh\n")) || bytes.Contains(whole, []byte("\r")) {
		t.Error("the installer starts with #!/bin/sh and has no carriage returns")
	}
	text := bytes.TrimRight(whole, "\n")
	lines := strings.Split(string(text), "\n")
	if got := lines[len(lines)-1]; got != `main "$@"` {
		t.Fatalf("the installer's last line is %q, not the one that starts it", got)
	}

	// What stands outside the functions: comments, the shell's settings,
	// names given to fixed values, and nothing that runs a program or
	// looks at the machine.
	outside := regexp.MustCompile(`^(#.*|set -[a-z]+|[A-Za-z_]+=[A-Za-z0-9_./:$-]*|export [A-Z_]+)?$`)
	begins := regexp.MustCompile(`^[a-z_]+\(\) \{( .* \})?$`)
	document := regexp.MustCompile(`<< '?([A-Z]+)'?$`)
	inside, until := false, ""
	for i, line := range lines[:len(lines)-1] {
		switch {
		case until != "":
			if line == until {
				until = ""
			}
			continue
		case inside && line == "}":
			inside = false
		case inside && (line == "" || strings.HasPrefix(line, "\t")):
		case !inside && begins.MatchString(line):
			inside = !strings.HasSuffix(line, " }")
		case !inside && outside.MatchString(line):
		default:
			t.Errorf("line %d would run before the whole script has arrived: %s", i+1, line)
		}
		if found := document.FindStringSubmatch(line); found != nil {
			until = found[1]
		}
	}
	if inside || until != "" {
		t.Error("the installer ends inside a function or a document")
	}

	// And so each shell takes it: the whole script, given an argument it
	// refuses, says so, which is the sign that it started; cut anywhere, it
	// does not get that far. The argument is one it refuses before it looks
	// at the machine, so the test changes nothing wherever it runs.
	const sign = "-purge goes with -uninstall"
	starts := func(shell []string, text []byte) bool {
		cmd := exec.Command(shell[0], append(shell[1:], "-s", "--", "-zone", "t.example.com", "-purge")...)
		cmd.Stdin = bytes.NewReader(text)
		out, _ := cmd.CombinedOutput()
		return bytes.Contains(out, []byte(sign))
	}
	// Every cut at the end of a line, and every cut inside the last one.
	var cuts []int
	for i, c := range text {
		if c == '\n' {
			cuts = append(cuts, i+1)
		}
	}
	for i := cuts[len(cuts)-1] + 1; i < len(text); i++ {
		cuts = append(cuts, i)
	}
	for _, shell := range shells(t) {
		if !starts(shell, whole) {
			t.Fatalf("%s: the whole installer does not say %q: the test would see nothing", shell, sign)
		}
		for _, cut := range cuts {
			if starts(shell, text[:cut]) {
				t.Errorf("%s: cut after %d bytes of %d, the installer still started", shell, cut, len(text))
			}
		}
	}
}

// The installer, run for real, as the operator of a new machine runs it:
// this machine becomes the server. It needs root and systemd, and leaves
// the machine as it found it; the workflow gives it a runner of its own
// (NOVRA_INSTALL_TEST=1).
//
// What it sees: a machine where something else answers DNS, or has port
// 443, is left alone; a configuration that cannot be written stops it
// before anything is touched, and a server that cannot start is not left
// trying; a first installation writes the configuration with a TLS and a
// DNS way in and a first user, runs the server as a user of its own, and
// the link it prints connects the real client over TLS; users are added
// through the running server; a second run brings a new program and keeps
// the key, the configuration and the users; a new program that does not
// start gives way to the one that ran; a release is fetched and compared
// with its checksums, and one from before the configuration file is
// refused; a server set up before the file is taken over with its zone and
// key, and the links given out then keep working; and what is removed is
// gone.
func TestInstaller(t *testing.T) {
	if os.Getenv("NOVRA_INSTALL_TEST") == "" {
		t.Skip("it installs a service on the machine it runs on: only where NOVRA_INSTALL_TEST is set")
	}
	if os.Geteuid() != 0 {
		t.Fatal("the installer needs root")
	}
	for _, path := range []string{installedProgram, installedDir, installedUnit, installedState} {
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("%s is already here: this is not a machine to try the installer on", path)
		}
	}
	script := installer(t)
	b := newBench(t)
	server, novra := b.programs()
	d := newDestinations(t)

	const zone = "t.example.com"
	install := func(args ...string) (stdout, stderr string, err error) {
		return b.run(exec.Command("sh", append([]string{script}, args...)...))
	}
	sh := func(line string) string {
		out, _ := exec.Command("sh", "-c", line).CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the unit:\n%s", sh("cat "+installedUnit))
			t.Logf("the configuration:\n%s", sh("cat "+installedConfig))
			t.Logf("the service:\n%s", sh("systemctl status --no-pager -l "+installedService+"; journalctl --no-pager -n 60 -u "+installedService))
			t.Logf("ports:\n%s", sh("ss -lunp 'sport = :53'; ss -ltnp 'sport = :53'; ss -ltnp 'sport = :443'; ss -lunp 'sport = :443'; ss -ltnp 'sport = :80'; ss -ltnp 'sport = :8443'"))
		}
		out, complaints, err := install("-uninstall", "-purge")
		t.Logf("in the end: %s%s (%v)", out, complaints, err)
	})

	// This machine's address, found as the installer finds it.
	probe, err := net.Dial("udp4", "1.1.1.1:53")
	if err != nil {
		t.Fatal(err)
	}
	address := probe.LocalAddr().(*net.UDPAddr).IP.String()
	probe.Close()
	// Which the installer is told: the address the world sees this runner
	// by cannot be reached from it.
	t.Setenv("NOVRA_ADDRESS", address)
	// Whether a resolver of the machine has port 53 on loopback, as the
	// one of systemd does: then the server answers on the machine's own
	// address and leaves that resolver alone.
	wantListen := ":53"
	if held, err := net.ListenPacket("udp4", "127.0.0.53:53"); err != nil {
		wantListen = address + ":53"
	} else {
		held.Close()
	}
	t.Logf("this machine is %s; the server should answer DNS on %s", address, wantListen)
	// Some machines have TCP port 443 taken already (a runner's own proxy,
	// on a loopback address): there the ways take other ports from the
	// start, as they would beside a website.
	tlsPort, realityPort := "443", "8443"
	if ln, err := net.Listen("tcp4", ":443"); err != nil {
		tlsPort, realityPort = "8443", "2087"
		t.Logf("TCP port 443 is taken here already: TLS should answer on %s, reality on %s", tlsPort, realityPort)
	} else {
		ln.Close()
	}

	// What the server is given beside its ways in: it may connect to this
	// machine, where the test's destinations are, and only to the ports
	// of some of them.
	fromFile := []string{"-zone", zone, "-binary", server, "-resolver", address, "-user", "hemn"}
	narrowed := []string{"--", "-allow-private", "-allow-ports", d.ports()}

	sum := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(data)
		return hex.EncodeToString(h[:])
	}
	running := func() int {
		t.Helper()
		if is := sh("systemctl is-active " + installedService); is != "active" {
			t.Fatalf("the service is %s", is)
		}
		pid, err := strconv.Atoi(sh("systemctl show -p MainPID --value " + installedService))
		if err != nil || pid == 0 {
			t.Fatalf("the service has no process: %v", err)
		}
		return pid
	}
	publicKey := func() string {
		t.Helper()
		return b.must("pubkey", exec.Command(server, "pubkey", "-key", installedKey))
	}
	linkOf := func(stdout string) string {
		t.Helper()
		found := regexp.MustCompile(`(?m)^\s+(novra://\S+)$`).FindStringSubmatch(stdout)
		if found == nil {
			t.Fatalf("the installer printed no link:\n%s", stdout)
		}
		return found[1]
	}
	userLink := func(name string) string {
		t.Helper()
		return linkIn(t, b.must("user show", exec.Command(installedProgram, "user", "show", name)))
	}
	has := func(what, text string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(text, part) {
				t.Errorf("%s does not say %q:\n%s", what, part, text)
			}
		}
	}
	connects := func(link string) {
		t.Helper()
		fetch, proxy, stop := b.connect(novra, link, d)
		d.carries(t, fetch, proxy)
		stop()
	}
	nothingLeft := func(why string) {
		t.Helper()
		for _, path := range []string{installedProgram, installedProgram + ".new", installedUnit, installedKey, installedConfig} {
			if _, err := os.Stat(path); err == nil {
				t.Errorf("%s, it left %s", why, path)
			}
		}
	}

	// Something else answers DNS on this machine's address, or has port
	// 443: it is left alone, and nothing is installed beside it.
	t.Log("— a machine where something else answers DNS")
	other, err := net.ListenPacket("udp4", address+":53")
	if err != nil {
		t.Fatal(err)
	}
	out, complaints, err := install(append(fromFile, narrowed...)...)
	other.Close()
	if err == nil {
		t.Fatalf("it installed beside another DNS server:\n%s", out)
	}
	has("the refusal", complaints, "Port 53 is taken on this machine", "something already answers DNS here, at "+address+":53")
	nothingLeft("refusing")
	// Something else has port 443, as a website would: TLS takes another
	// port, says so, and the website is left alone.
	t.Log("— a machine where something else has port 443")
	var web net.Listener
	if tlsPort == "443" {
		if web, err = net.Listen("tcp4", ":443"); err != nil {
			t.Fatal(err)
		}
	}
	out, complaints, err = install(append(fromFile, narrowed...)...)
	if err != nil {
		if web != nil {
			web.Close()
		}
		t.Fatalf("beside another server on port 443: %v\n%s\n%s", err, out, complaints)
	}
	has("the installer", out, "TCP port 443 is taken here", "TLS answers on port 8443 instead", "It answers TLS on :8443.", "TCP port 8443")
	if got := userLink("hemn"); !strings.Contains(sh("cat "+installedConfig), `"listen": ":8443"`) || got == "" {
		t.Errorf("the TLS way is not on 8443:\n%s", sh("cat "+installedConfig))
	}
	if web != nil {
		if conn, err := net.DialTimeout("tcp", "127.0.0.1:443", 2*time.Second); err == nil {
			conn.Close() // the other server still has it
		} else {
			t.Errorf("the other server lost port 443: %v", err)
		}
		web.Close()
	}
	if _, complaints, err := install("-uninstall", "-purge"); err != nil {
		t.Fatalf("removing: %v %s", err, complaints)
	}
	nothingLeft("removing it")

	// A configuration that cannot be written stops it before anything is
	// written or started.
	t.Log("— a configuration that cannot be written")
	out, complaints, err = install(append(fromFile, "--", "-mode", "nonsense")...)
	if err == nil {
		t.Fatalf("a server that cannot start was installed:\n%s", out)
	}
	has("the installer", complaints, `unknown mode "nonsense"`, "the configuration could not be written")
	nothingLeft("with a configuration that cannot be written")

	// A way that cannot listen does not keep the server from starting:
	// the others are served, and the installer names it.
	t.Log("— a first server with a way that cannot listen")
	out, complaints, err = install(append(append(fromFile, "-listen", "192.0.2.1:53"), narrowed...)...)
	if err != nil {
		t.Fatalf("a server with a way that cannot listen was not installed: %v\n%s\n%s", err, out, complaints)
	}
	has("the installer", out, "Some ways in cannot listen", "dns on udp 192.0.2.1:53", "It answers TLS on :"+tlsPort+".")
	running()
	if _, complaints, err := install("-uninstall", "-purge"); err != nil {
		t.Fatalf("removing: %v %s", err, complaints)
	}

	// A server that cannot start, on a machine that has none: the
	// installer says so, and leaves nothing that goes on trying.
	t.Log("— a first server that does not start")
	failing := filepath.Join(b.dir, "server-that-fails")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\ncase \"$1\" in\nrun) echo 'it does not start' >&2; exit 1 ;;\n*) exec "+server+" \"$@\" ;;\nesac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	failsFrom := append([]string{}, fromFile...)
	for i := range failsFrom {
		if failsFrom[i] == server {
			failsFrom[i] = failing
		}
	}
	out, complaints, err = install(append(failsFrom, narrowed...)...)
	if err == nil {
		t.Fatalf("a server that cannot start was installed:\n%s", out)
	}
	has("the installer", complaints, "novra-server did not stay up; what it said is above")
	if is := sh("systemctl is-active " + installedService); is == "active" || is == "activating" {
		t.Errorf("the server that cannot start is %s", is)
	}
	if is := sh("systemctl is-enabled " + installedService); is != "disabled" {
		t.Errorf("the server that cannot start is %s, so it would be tried again with the machine", is)
	}
	if _, complaints, err := install("-uninstall", "-purge"); err != nil {
		t.Fatalf("removing what did not start: %v %s", err, complaints)
	}

	// The first installation.
	t.Log("— a first installation")
	congestionBefore := sh("cat /proc/sys/net/ipv4/tcp_congestion_control")
	out, complaints, err = install(append(fromFile, narrowed...)...)
	if err != nil {
		t.Fatalf("installing: %v\n%s\n%s", err, out, complaints)
	}
	t.Logf("\n%s", out)
	has("the installer", out,
		"It runs as the service novra-server, from "+installedConfig+".",
		"It answers TLS on :"+tlsPort+".",
		"It answers DNS for the zone "+zone+" on "+wantListen+".",
		"Open TCP port "+tlsPort+", and port 53 for UDP and for TCP",
		"     ns-t.example.com.  A    "+address+"\n",
		"     t.example.com.     NS   ns-t.example.com.\n",
		"Give hemn this link.",
		"▀",
		"The key is "+installedKey+".")
	if strings.Contains(out, "takes the place of") || strings.Contains(out, "keep working") {
		t.Error("a first installation says it takes the place of another")
	}
	link := linkOf(out)
	if want := userLink("hemn"); link != want {
		t.Errorf("the link printed is not hemn's:\n%s\n%s", link, want)
	}
	first := running()
	if is := sh("systemctl is-enabled " + installedService); is != "enabled" {
		t.Errorf("the service is %s, so it would not start with the machine", is)
	}
	// It runs as its own user, which may read the keys and not change
	// them, and writes its configuration and what users used.
	as, err := user.Lookup(installedUser)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat("/proc/" + strconv.Itoa(first)); err != nil {
		t.Fatal(err)
	} else if owner := strconv.Itoa(int(info.Sys().(*syscall.Stat_t).Uid)); owner != as.Uid || owner == "0" {
		t.Errorf("the server runs as user %s, not as %s (%s)", owner, installedUser, as.Uid)
	}
	for path, want := range map[string]struct {
		mode  os.FileMode
		owner string
	}{
		installedKey:              {0o640, "0"},
		installedDir + "/tls.crt": {0o640, "0"},
		installedDir + "/tls.key": {0o640, "0"},
		installedDir:              {0o770, "0"},
		installedConfig:           {0o600, as.Uid},
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		owner := info.Sys().(*syscall.Stat_t)
		if info.Mode().Perm() != want.mode || strconv.Itoa(int(owner.Uid)) != want.owner || strconv.Itoa(int(owner.Gid)) != as.Gid {
			t.Errorf("%s is %v of user %d and group %d; it should be %v of user %s and the group of %s (%s)",
				path, info.Mode().Perm(), owner.Uid, owner.Gid, want.mode, want.owner, installedUser, as.Gid)
		}
	}
	if sum(installedProgram) != sum(server) {
		t.Error("the program installed is not the one given")
	}
	key := publicKey()
	connects(link)
	// BBR, where the kernel has it: the server may choose it, and its
	// TLS way's connections have it; the machine's default is as it was.
	if after := sh("cat /proc/sys/net/ipv4/tcp_congestion_control"); after != congestionBefore {
		t.Errorf("the machine's congestion control was %s, and is %s after the installation", congestionBefore, after)
	}
	if strings.Contains(sh("cat /proc/sys/net/ipv4/tcp_available_congestion_control"), "bbr") {
		if allowed := sh("cat /proc/sys/net/ipv4/tcp_allowed_congestion_control"); !strings.Contains(allowed, "bbr") {
			t.Errorf("BBR is not among what a program may choose: %s", allowed)
		}
		if said := sh("journalctl --no-pager -u " + installedService + " | grep 'serving TLS'"); !strings.Contains(said, "congestion=bbr") {
			t.Errorf("the TLS way does not use BBR: %s", said)
		}
		for _, path := range []string{"/etc/modules-load.d/novra-server.conf"} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("BBR is not loaded at boot: %v", err)
			}
		}
	} else {
		t.Log("this kernel has no BBR")
		has("the installer", out, "This machine's kernel has no BBR")
	}

	// Users through the running server: one added connects, and what
	// hemn used shows.
	t.Log("— users")
	aliLink := linkIn(t, b.must("user add", exec.Command(installedProgram, "user", "add", "ali", "-quota", "10GB", "-days", "30")))
	connects(aliLink)
	list := b.must("user list", exec.Command(installedProgram, "user", "list"))
	t.Logf("\n%s", list)
	if !regexp.MustCompile(`(?m)^hemn\s+\d+(\.\d+)? kB`).MatchString(list) || !strings.Contains(list, "10.00 GB") {
		t.Errorf("the list does not show what hemn used, or ali's quota:\n%s", list)
	}

	// A second run brings a new program in, and keeps the key, the
	// configuration and the users: the links people have go on working.
	t.Log("— a second run")
	config := sh("cat " + installedConfig)
	out, complaints, err = install(append(fromFile, narrowed...)...)
	if err != nil {
		t.Fatalf("a second run: %v\n%s\n%s", err, out, complaints)
	}
	has("the second run", out, "It takes the place of: novra-server ", "The configuration "+installedConfig+" is kept", "ali ")
	if publicKey() != key || userLink("hemn") != link || userLink("ali") != aliLink || sh("cat "+installedConfig) != config {
		t.Error("a second run changed the key, the configuration or a link")
	}
	second := running()
	if second == first {
		t.Error("a second run left the old process running")
	}
	// The server that stopped wrote what users used, where it may.
	if state, err := os.ReadFile(installedState + "/state.json"); err != nil || !strings.Contains(string(state), `"hemn"`) {
		t.Errorf("the state file: %s %v", state, err)
	}
	connects(link)

	// A run where something else took the management API's port since:
	// the API moves to a free one, and the server comes up, its users
	// reached through it.
	t.Log("— the API's port taken")
	apiAt := strings.TrimSpace(b.must("api", exec.Command(installedProgram, "api")))
	sh("systemctl stop novra-server")
	holder, err := net.Listen("tcp", apiAt)
	if err != nil {
		t.Fatalf("holding %s: %v", apiAt, err)
	}
	out, complaints, err = install(append(fromFile, narrowed...)...)
	holder.Close()
	if err != nil {
		t.Fatalf("a run with the API's port taken: %v\n%s\n%s", err, out, complaints)
	}
	_, apiPort, _ := net.SplitHostPort(apiAt)
	has("the run with the API's port taken", out, "TCP port "+apiPort+" is taken here", "the management API answers on port")
	if moved := strings.TrimSpace(b.must("api", exec.Command(installedProgram, "api"))); moved == apiAt {
		t.Errorf("the API is still on %s", moved)
	}
	if list := b.must("user list", exec.Command(installedProgram, "user", "list")); !strings.Contains(list, "ali") {
		t.Errorf("the users through the moved API:\n%s", list)
	}
	connects(link)

	// A run with -panel: the management API over HTTPS on that port, with
	// a certificate the server may read, and a line for NovraPanel, which
	// reaches the server as the line says.
	t.Log("— a panel")
	out, complaints, err = install("-binary", server, "-panel", "8090")
	if err != nil {
		t.Fatalf("a run with -panel: %v\n%s\n%s", err, out, complaints)
	}
	has("the run with -panel", out, "TCP port 8090", "In NovraPanel, add this server with this line.")
	found := regexp.MustCompile(`(?m)^\s+(novra-api://\S+)$`).FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("no line for the panel:\n%s", out)
	}
	panelURL, err := url.Parse(found[1])
	if err != nil || !strings.HasSuffix(panelURL.Host, ":8090") {
		t.Fatalf("the panel's line %q: %v", found[1], err)
	}
	pin := panelURL.Query().Get("pin")
	for _, path := range []string{installedDir + "/api.crt", installedDir + "/api.key"} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if owner := info.Sys().(*syscall.Stat_t); info.Mode().Perm() != 0o640 || owner.Uid != 0 || strconv.Itoa(int(owner.Gid)) != as.Gid {
			t.Errorf("%s is %v of user %d and group %d", path, info.Mode().Perm(), owner.Uid, owner.Gid)
		}
	}
	panelClient := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, // the pin is checked
		VerifyConnection: func(cs tls.ConnectionState) error {
			h := sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if hex.EncodeToString(h[:]) != pin {
				return fmt.Errorf("not the pinned certificate")
			}
			return nil
		},
	}}}
	req, _ := http.NewRequest(http.MethodGet, "https://127.0.0.1:8090/api/users", nil)
	req.Header.Set("Authorization", "Bearer "+panelURL.Query().Get("token"))
	resp, err := panelClient.Do(req)
	if err != nil {
		t.Fatalf("the API, as the panel reaches it: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ali"`) || !strings.Contains(string(body), `"hemn"`) {
		t.Errorf("the users, through the panel's way: %d %s", resp.StatusCode, body)
	}
	if list := b.must("user list", exec.Command(installedProgram, "user", "list")); !strings.Contains(list, "ali ") {
		t.Errorf("the user command, with the API over HTTPS:\n%s", list)
	}
	running()
	connects(link)

	// A new one that does not start: the one that ran comes back.
	t.Log("— a new server that does not start")
	broken := filepath.Join(b.dir, "broken-server")
	if err := os.WriteFile(broken, []byte("#!/bin/sh\ncase \"$1\" in\nversion) echo 'novra-server broken' ;;\nhelp) echo 'novra-server init' ;;\n*) exit 1 ;;\nesac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := sh("cat " + installedUnit)
	out, complaints, err = install("-binary", broken)
	if err == nil {
		t.Fatalf("a server that cannot start was installed:\n%s", out)
	}
	t.Logf("\n%s", complaints)
	has("the installer", complaints, "the one that ran before is back")
	if after := sh("cat " + installedUnit); after != before {
		t.Errorf("the unit of the server that ran is not back:\n%s", after)
	}
	if sum(installedProgram) != sum(server) {
		t.Error("the program that ran is not back")
	}
	running()
	connects(link)

	// A release, fetched: what is fetched is compared with the release's
	// checksums, and what does not match them is not installed.
	t.Log("— a release's files")
	file := "novra-server-linux-" + runtime.GOARCH
	program, err := os.ReadFile(server)
	if err != nil {
		t.Fatal(err)
	}
	sums := ""
	release := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + file:
			w.Write(program)
		case "/sha256sums.txt":
			fmt.Fprint(w, sums)
		default:
			http.NotFound(w, r)
		}
	}))
	defer release.Close()
	fetched := []string{"-from", release.URL + "/"}
	good := sha256.Sum256(program)
	bad := sha256.Sum256([]byte("another program"))
	line := func(h [32]byte, name string) string { return hex.EncodeToString(h[:]) + "  " + name + "\n" }
	held := running()
	for _, c := range []struct {
		sums, says string
	}{
		{line(bad, file), "what was fetched is not what the checksums of the release name"},
		{line(good, file+".exe") + line(good, "x"+file), "the checksums of the release do not name " + file},
		{"", "the checksums of the release do not name " + file},
	} {
		sums = c.sums
		out, complaints, err := install(fetched...)
		if err == nil {
			t.Fatalf("with the checksums %q the program was installed:\n%s", c.sums, out)
		}
		has("the refusal", complaints, c.says)
		if running() != held {
			t.Errorf("with the checksums %q the running server was touched", c.sums)
		}
		if _, err := os.Stat(installedProgram + ".new"); err == nil {
			t.Error("the program that was refused was left behind")
		}
	}
	sums = line(bad, "novra-server-linux-other") + line(good, file)
	out, complaints, err = install(fetched...)
	if err != nil {
		t.Fatalf("installing what was fetched: %v\n%s\n%s", err, out, complaints)
	}
	has("the installer", out, "Fetching "+release.URL+"/"+file)
	if userLink("hemn") != link || sum(installedProgram) != sum(server) {
		t.Error("what was fetched is not what is installed, or the link changed")
	}
	if running() == held {
		t.Error("the fetched program was not started")
	}
	connects(link)

	// A release from before the configuration file, from where releases
	// really are: refused, and the running server is not touched.
	t.Log("— a release from before the configuration file")
	held = running()
	out, complaints, err = install("-version", "v0.18.0")
	if err == nil {
		t.Fatalf("a release without a configuration file was installed:\n%s", out)
	}
	has("the refusal", out+complaints, "Fetching https://github.com/iprodev/NovraServer/releases/download/v0.18.0/"+file, "has no configuration file")
	if running() != held || sum(installedProgram) != sum(server) {
		t.Error("refusing an old release, the running server was touched")
	}

	// Removed, the service and the program are gone, and the key, the
	// configuration and what users used stay; installed again, the users'
	// links are the same.
	t.Log("— removing it")
	out, complaints, err = install("-uninstall")
	if err != nil {
		t.Fatalf("removing: %v\n%s\n%s", err, out, complaints)
	}
	has("the installer", out, "are still in "+installedDir)
	for _, path := range []string{installedProgram, installedUnit, "/etc/modules-load.d/novra-server.conf", "/etc/sysctl.d/90-novra-server.conf"} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("removed, %s is still there", path)
		}
	}
	if is := sh("systemctl is-active " + installedService); is == "active" {
		t.Error("removed, the service still runs")
	}
	if publicKey() != key {
		t.Error("removing the server changed its key")
	}
	out, complaints, err = install("-binary", server)
	if err != nil {
		t.Fatalf("installing again: %v\n%s\n%s", err, out, complaints)
	}
	if userLink("hemn") != link {
		t.Error("installed again, hemn has another link")
	}
	connects(link)

	// A server set up before the configuration file: its key, and a unit
	// that names its zone. It is taken over with both, and lets the links
	// given out then in.
	t.Log("— a server set up before the configuration file")
	if _, complaints, err := install("-uninstall"); err != nil {
		t.Fatalf("removing: %v %s", err, complaints)
	}
	if err := os.Remove(installedConfig); err != nil {
		t.Fatal(err)
	}
	oldUnit := "[Service]\nExecStart=" + installedProgram + " run -zone " + zone + " -key " + installedKey + " -listen " + wantListen + "\n"
	if err := os.WriteFile(installedUnit, []byte(oldUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	oldLink := b.must("link", exec.Command(server, "link", "-zone", zone, "-key", installedKey, "-resolver", address))
	out, complaints, err = install(append([]string{"-binary", server, "-resolver", address}, narrowed...)...)
	if err != nil {
		t.Fatalf("taking over a server set up before: %v\n%s\n%s", err, out, complaints)
	}
	t.Logf("\n%s", out)
	has("the installer", out, "It answers DNS for the zone "+zone, "Give user1 this link.", "keep working")
	if publicKey() != key {
		t.Error("taking over a server set up before changed its key")
	}
	if config := sh("cat " + installedConfig); !strings.Contains(config, `"keyless": true`) {
		t.Errorf("the configuration does not let the old links in:\n%s", config)
	}
	connects(oldLink)
	connects(linkOf(out))

	// The other ways in, on a machine set up anew: reality, which shows
	// whoever is not the server's client the real site; QUIC on UDP port
	// 443 and on a range of ports, its packets scrambled; and the way
	// through a CDN, whose CDN is not here, so that it is seen to answer
	// on port 80 and no more. The link holds each, and the client connects
	// over reality and over QUIC alone.
	t.Log("— reality, QUIC and a CDN")
	if _, complaints, err := install("-uninstall", "-purge"); err != nil {
		t.Fatalf("removing: %v %s", err, complaints)
	}
	const site, siteName, cdnName, hops = "www.example.com:443", "www.example.com", "cdn.example.com", "23400-23415"
	out, complaints, err = install(append(append(fromFile, "-reality", site, "-quic-ports", hops, "-quic-obfs", "-cdn", cdnName, "-xhttp", "-ssh"), narrowed...)...)
	if err != nil {
		t.Fatalf("installing with the other ways: %v\n%s\n%s", err, out, complaints)
	}
	t.Logf("\n%s", out)
	has("the installer", out,
		"It answers TLS on :"+tlsPort+".",
		"It answers reality on :"+realityPort+".",
		"It answers the CDN for "+cdnName+" on :80.",
		"It answers QUIC on UDP :443 and on UDP "+hops+".",
		"It answers XHTTP on :2053.",
		"It answers SSH on :2222.",
		"TCP port "+realityPort, "TCP port 80", "UDP port 443 and UDP ports "+hops, "TCP port 2053", "TCP port 2222",
		"At Cloudflare",
		"Give hemn this link.")
	link = linkOf(out)
	for _, way := range []string{"tls", "reality", "cdn", "quic", "xhttp", "ssh"} {
		onlyWay(t, link, way)
	}
	connects(onlyWay(t, link, "reality"))
	connects(onlyWay(t, link, "quic"))
	connects(onlyWay(t, link, "xhttp"))
	connects(onlyWay(t, link, "ssh"))

	// A connection outlives its way: during a slow download over TLS, a
	// censor drops every packet to TCP port 443, and says nothing. Once
	// every way of the session has been silent a few seconds, a way of
	// another kind is made beside them (core v0.69.0): QUIC answers, the
	// session moves to it, and the download goes on to its last byte, far
	// sooner than a way given up and found again would let it.
	t.Log("— a download that outlives its way")
	movesOver := onlyWay(t, link, "tls", "quic")
	fetch, proxy, stop := b.connect(novra, movesOver, d)
	d.carries(t, fetch, proxy)
	said := b.last
	big, bigSum := d.origin.URL+"/slow", sha256.Sum256(d.slowBody())
	type download struct {
		got []byte
		err error
	}
	downloaded := make(chan download, 1)
	go func() {
		through := &http.Client{Timeout: 4 * time.Minute, Transport: &http.Transport{
			Proxy: http.ProxyURL(&url.URL{Scheme: "socks5", Host: proxy}), DisableKeepAlives: true,
		}}
		resp, err := through.Get(big)
		if err != nil {
			downloaded <- download{err: err}
			return
		}
		defer resp.Body.Close()
		got, err := io.ReadAll(resp.Body)
		downloaded <- download{got, err}
	}()
	time.Sleep(3 * time.Second)
	drop := []string{"OUTPUT", "-p", "tcp", "-d", address, "--dport", tlsPort, "-j", "DROP"}
	if out, err := exec.Command("iptables", append([]string{"-I"}, drop...)...).CombinedOutput(); err != nil {
		t.Fatalf("iptables: %v %s", err, out)
	}
	dropped := time.Now()
	undrop := func() { exec.Command("iptables", append([]string{"-D"}, drop...)...).Run() }
	t.Cleanup(undrop)
	select {
	case r := <-downloaded:
		if r.err != nil {
			t.Fatalf("the download did not outlive its way: %v after %d bytes", r.err, len(r.got))
		}
		if sha256.Sum256(r.got) != bigSum {
			t.Fatalf("what came down is not what was sent: %d bytes", len(r.got))
		}
		took := time.Since(dropped)
		t.Logf("%d MiB, the way under it dropped after 3 s, done %v after", len(r.got)>>20, took.Round(time.Second))
		if took > 25*time.Second {
			t.Errorf("the download went on %v after the drop: the way kept ready did not take over at once", took.Round(time.Second))
		}
	case <-time.After(4 * time.Minute):
		t.Fatal("the download did not end")
	}
	// The session's bytes can go on over the way made beside the stopped
	// one before the client moves to it, and the download end first: the
	// move is waited for, the way under it still dropped.
	movedToQUIC := func() bool {
		for _, line := range strings.Split(said.String(), "\n") {
			if strings.Contains(line, "msg=\"moved to another way\"") && strings.Contains(line, "chain=\"relay > quic > direct\"") {
				return true
			}
		}
		return false
	}
	for end := time.Now().Add(45 * time.Second); !movedToQUIC() && time.Now().Before(end); {
		time.Sleep(500 * time.Millisecond)
	}
	undrop()
	if !movedToQUIC() {
		t.Errorf("the client did not say the session moved to QUIC:\n%s", said.String())
	}
	stop()

	// Someone who is not the server's client, as a censor that probes,
	// gets the real site, with its own certificate.
	probe2, err := tls.DialWithDialer(&net.Dialer{Timeout: 20 * time.Second}, "tcp", net.JoinHostPort(address, realityPort), &tls.Config{ServerName: siteName})
	if err != nil {
		t.Errorf("reality did not show a stranger the real site %s: %v", site, err)
	} else {
		probe2.Close()
	}
	// The CDN's way: the page on its other paths, and on its own path an
	// answer that is not the page, as it waits for a WebSocket.
	plain := &http.Client{Timeout: 20 * time.Second}
	get := func(path string) (int, string) {
		t.Helper()
		resp, err := plain.Get("http://" + address + path)
		if err != nil {
			t.Fatalf("the CDN's way on port 80: %v", err)
		}
		defer resp.Body.Close()
		page, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(page)
	}
	if status, page := get("/"); status != 200 || !strings.Contains(page, "<h1>Welcome</h1>") {
		t.Errorf("the CDN's way does not give its page on port 80: %d %q", status, page)
	}
	secret := regexp.MustCompile(`"path": "(/[0-9a-f]+)"`).FindStringSubmatch(sh("cat " + installedConfig))
	if secret == nil {
		t.Fatalf("the configuration has no path for the CDN's way:\n%s", sh("cat "+installedConfig))
	}
	if status, page := get(secret[1]); status == 200 || strings.Contains(page, "Welcome") {
		t.Errorf("the CDN's way gives its page on its own path: %d %q", status, page)
	}

	// A server for NovraPanel alone: no way in and no user; the panel adds
	// a way through the API, which serves at once, and a user, whose link
	// the client connects with.
	t.Log("— a server for the panel alone")
	if _, complaints, err := install("-uninstall", "-purge"); err != nil {
		t.Fatalf("removing: %v %s", err, complaints)
	}
	out, complaints, err = install(append([]string{"-bare", "-panel", "8091", "-binary", server}, narrowed...)...)
	if err != nil {
		t.Fatalf("installing for the panel alone: %v\n%s\n%s", err, out, complaints)
	}
	t.Logf("\n%s", out)
	has("the installer, for the panel alone", out, "TCP port 8091", "In NovraPanel, add this server with this line.", "It has no way in and no user yet")
	if strings.Contains(out, "It answers") || strings.Contains(out, "this link") {
		t.Errorf("a server with no way in is said to answer, or to have a link:\n%s", out)
	}
	running()
	found = regexp.MustCompile(`(?m)^\s+(novra-api://\S+)$`).FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("no line for the panel:\n%s", out)
	}
	if panelURL, err = url.Parse(found[1]); err != nil || panelURL.Hostname() != address {
		t.Fatalf("the panel's line %q: %v", found[1], err)
	}
	pin = panelURL.Query().Get("pin")
	asPanel := func(method, path string, body any, out any) int {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, "https://127.0.0.1:8091"+path, r)
		req.Header.Set("Authorization", "Bearer "+panelURL.Query().Get("token"))
		resp, err := panelClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s, as the panel: %v", method, path, err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if out != nil && resp.StatusCode < 300 {
			if err := json.Unmarshal(data, out); err != nil {
				t.Fatalf("%s %s: %v %s", method, path, err, data)
			}
		}
		if resp.StatusCode >= 300 {
			t.Logf("%s %s: %d %s", method, path, resp.StatusCode, data)
		}
		return resp.StatusCode
	}
	var ways []map[string]any
	if code := asPanel(http.MethodGet, "/api/inbounds", nil, &ways); code != http.StatusOK || len(ways) != 0 {
		t.Fatalf("the ways of a server for the panel alone: %d %v", code, ways)
	}
	var way map[string]any
	if code := asPanel(http.MethodPost, "/api/inbounds", map[string]any{"type": "tls"}, &way); code != http.StatusCreated || way["state"] != "serving" {
		t.Fatalf("a TLS way added as the panel: %d %v", code, way)
	}
	t.Logf("the way added: %v", way)
	var bob map[string]any
	if code := asPanel(http.MethodPost, "/api/users", map[string]any{"name": "bob"}, &bob); code != http.StatusCreated || bob["link"] == nil {
		t.Fatalf("a user added as the panel: %d %v", code, bob)
	}
	running()
	connects(bob["link"].(string))
	// The certificate the server made for the way, when it was added, is
	// its own to read, and the installer's next run keeps it so.
	if info, err := os.Stat(installedDir + "/tls.crt"); err != nil {
		t.Errorf("the way's certificate: %v", err)
	} else if owner := info.Sys().(*syscall.Stat_t); strconv.Itoa(int(owner.Uid)) != as.Uid {
		t.Errorf("the way's certificate is of user %d", owner.Uid)
	}
	if list := b.must("ways", exec.Command(installedProgram, "ways")); !strings.Contains(list, "serving") {
		t.Errorf("the ways, as the command lists them:\n%s", list)
	}
	out, complaints, err = install("-binary", server)
	if err != nil {
		t.Fatalf("the server for the panel, brought up to date: %v\n%s\n%s", err, out, complaints)
	}
	if strings.Contains(out, "cannot listen") {
		t.Errorf("after an update, a way cannot listen:\n%s", out)
	}
	connects(bob["link"].(string))

	// Handed to a panel, asking nothing: the panel's Add server gave an
	// address, which the installer sends the line to; the stand-in panel
	// reaches the server through it, adds a user, and answers. The usual
	// ways are there, and no user of the installer's own.
	t.Log("— handed to a panel as it is installed")
	if _, complaints, err := install("-uninstall", "-purge"); err != nil {
		t.Fatalf("removing: %v %s", err, complaints)
	}
	var carol map[string]any
	joinedAs := ""
	panel := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got struct{ Line, Name string }
		if r.URL.Path != "/p/join/tok" || json.NewDecoder(r.Body).Decode(&got) != nil {
			http.NotFound(w, r)
			return
		}
		line, err := url.Parse(got.Line)
		if err != nil || line.Scheme != "novra-api" {
			http.Error(w, `{"error":"not a line"}`, http.StatusBadRequest)
			return
		}
		pin = line.Query().Get("pin")
		panelURL = line
		req, _ := http.NewRequest(http.MethodPost, "https://127.0.0.1:"+line.Port()+"/api/users", strings.NewReader(`{"name":"carol"}`))
		req.Header.Set("Authorization", "Bearer "+line.Query().Get("token"))
		resp, err := panelClient.Do(req)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			json.NewEncoder(w).Encode(map[string]string{"error": "the server's API does not answer: " + err.Error()})
			return
		}
		json.NewDecoder(resp.Body).Decode(&carol)
		resp.Body.Close()
		joinedAs = got.Name
		json.NewEncoder(w).Encode(map[string]string{"id": "s1", "name": got.Name})
	}))
	defer panel.Close()
	spki := sha256.Sum256(panel.Certificate().RawSubjectPublicKeyInfo)
	joinAt := panel.URL + "/p/join/tok#pin=" + hex.EncodeToString(spki[:])
	out, complaints, err = install(append([]string{"-join", joinAt, "-binary", server}, narrowed...)...)
	if err != nil {
		t.Fatalf("installing for a panel: %v\n%s\n%s", err, out, complaints)
	}
	t.Logf("\n%s", out)
	has("the installer, handed to a panel", out, "This server is in the panel now, as", "Add its customers in the panel", "It answers TLS", "It answers XHTTP", "It answers SSH", "It answers QUIC", "It answers WebRTC on UDP :7882.")
	if strings.Contains(out, "this link") || joinedAs == "" || carol["link"] == nil {
		t.Fatalf("handed to a panel: joined as %q, carol %v:\n%s", joinedAs, carol, out)
	}
	running()
	if config := sh("cat " + installedConfig); strings.Contains(config, `"name": "user1"`) {
		t.Errorf("a server for a panel has a user of the installer's own:\n%s", config)
	}
	connects(onlyWay(t, carol["link"].(string), "tls"))
	if is := sh("systemctl is-active novra-server-update.path"); is != "active" {
		t.Errorf("the watcher for updates is %s", is)
	}

	// The panel asks for an update; the watcher brings the server to the
	// newest release, and says how it went.
	asPanel = func(method, path string, body any, out any) int {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, "https://127.0.0.1:"+panelURL.Port()+path, r)
		req.Header.Set("Authorization", "Bearer "+panelURL.Query().Get("token"))
		resp, err := panelClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s, as the panel: %v", method, path, err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if out != nil && resp.StatusCode < 300 {
			json.Unmarshal(data, out)
		}
		return resp.StatusCode
	}
	// The newest release may be older than this program, and not know
	// the ways it adds by itself: those are taken away first, so that the
	// update is tried on a configuration the release can read.
	var inbounds []struct {
		N    int    `json:"n"`
		Type string `json:"type"`
	}
	asPanel(http.MethodGet, "/api/inbounds", nil, &inbounds)
	for i := len(inbounds) - 1; i >= 0; i-- {
		if inbounds[i].Type == "webrtc" {
			asPanel(http.MethodDelete, fmt.Sprintf("/api/inbounds/%d", inbounds[i].N), nil, nil)
		}
	}
	if code := asPanel(http.MethodPost, "/api/update", map[string]string{"version": "latest"}, nil); code != http.StatusAccepted {
		t.Fatalf("an update asked for: %d", code)
	}
	var result struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
	}
	deadline := time.Now().Add(3 * time.Minute)
	for {
		raw, err := os.ReadFile(installedDir + "/update-result.json")
		if err == nil && json.Unmarshal(raw, &result) == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no update result: %s", sh("journalctl --no-pager -n 40 -u novra-server-update"))
		}
		time.Sleep(2 * time.Second)
	}
	if !result.OK || !strings.HasPrefix(result.Version, "v") {
		t.Errorf("the update: %+v\n%s", result, sh("journalctl --no-pager -n 40 -u novra-server-update"))
	}
	t.Logf("brought up to date by the panel: %+v", result)
	running()

	out, complaints, err = install("-uninstall", "-purge")
	if err != nil {
		t.Fatalf("removing all of it: %v\n%s\n%s", err, out, complaints)
	}
	for _, path := range []string{"/etc/systemd/system/novra-server-update.path", "/usr/local/lib/novra-server/update"} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("removed, %s is still there", path)
		}
	}
	for _, path := range []string{installedProgram, installedUnit, installedDir, installedState} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("removed with its key, %s is still there", path)
		}
	}
	if _, err := user.Lookup(installedUser); err == nil {
		t.Errorf("removed with its key, the user %s is still there", installedUser)
	}

	// At a terminal it asks, each question with an answer that Enter
	// takes: set up here, this machine's address, no domain name, its own
	// certificate (Enter each), the ways tls and ssh, the first user dara,
	// no panel (Enter).
	if _, err := exec.LookPath("script"); err != nil {
		t.Log("no script(1) here to give the installer a terminal: the questions are not tried")
		return
	}
	asking := exec.Command("script", "-qec", "sh "+script+" -binary "+server, "/dev/null")
	asking.Stdin = strings.NewReader("\n\n\n\ntls ssh\ndara\n\n")
	asking.Env = append(os.Environ(), "NO_COLOR=1")
	answered, err := asking.CombinedOutput()
	text := strings.ReplaceAll(string(answered), "\r", "")
	t.Logf("\n%s", text)
	if err != nil {
		t.Fatalf("installing at a terminal: %v", err)
	}
	has("the installer at a terminal", text,
		"A few questions; Enter takes what is in [brackets].",
		"This machine's address, as the world reaches it ["+address+"]",
		"The certificate of the ways over TLS:",
		"novra-server is installed",
		"It answers TLS on",
		"It answers SSH on",
		"Give dara this link.",
		"novra-server uninstall")
	config = sh("cat " + installedConfig)
	if !strings.Contains(config, `"type": "ssh"`) || strings.Contains(config, `"type": "quic"`) || strings.Contains(config, `"type": "xhttp"`) {
		t.Errorf("the ways asked for are tls and ssh alone:\n%s", config)
	}
	if link := linkOf(text); link != userLink("dara") {
		t.Errorf("the link printed is not dara's: %s", link)
	}
	running()
	if out, complaints, err := install("-uninstall", "-purge"); err != nil {
		t.Fatalf("removing what was installed at a terminal: %v\n%s\n%s", err, out, complaints)
	}
}

// onlyWay is the link with only its ways whose session is one of ways, in
// the link's order: the client tries all the ways of a link, and the test
// wants to see these work.
func onlyWay(t *testing.T, link string, ways ...string) string {
	t.Helper()
	compressed, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(link, "novra://"))
	if err != nil {
		t.Fatalf("the link: %v", err)
	}
	raw, err := io.ReadAll(flate.NewReader(bytes.NewReader(compressed)))
	if err != nil {
		t.Fatalf("the link: %v", err)
	}
	var profile map[string]any
	if err := json.Unmarshal(raw, &profile); err != nil {
		t.Fatalf("the link: %v", err)
	}
	// A way over TLS is there in each form of its handshake: all of them
	// are kept.
	var kept []any
	seen := map[string]bool{}
	for _, c := range profile["chains"].([]any) {
		if session, _ := c.(map[string]any)["session"].(map[string]any); session != nil && slices.Contains(ways, session["type"].(string)) {
			kept = append(kept, c)
			seen[session["type"].(string)] = true
		}
	}
	if len(seen) != len(ways) {
		t.Fatalf("the link has %d of the ways %v:\n%s", len(seen), ways, raw)
	}
	profile["chains"] = kept
	if raw, err = json.Marshal(profile); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.BestCompression)
	w.Write(raw)
	w.Close()
	return "novra://" + base64.RawURLEncoding.EncodeToString(buf.Bytes())
}
