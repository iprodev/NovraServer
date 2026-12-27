// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iprodev/novracore/certs"
	"github.com/iprodev/novracore/server"
	"github.com/iprodev/novracore/sharelink"
)

// The XHTTP and SSH ways, the forms of the handshake, and certificate
// files, as init writes them.
func TestInitXHTTPAndSSH(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	status, out, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-user", "hemn", "-api", "off",
		"-xhttp", "-ssh", "-forms", "whole,sni")
	if status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	f, err := server.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Inbounds) != 3 {
		t.Fatalf("the ways: %+v", f.Inbounds)
	}
	tl, x, s := f.Inbounds[0], f.Inbounds[1], f.Inbounds[2]
	if strings.Join(tl.Forms, ",") != "whole,sni" {
		t.Errorf("tls: %+v", tl)
	}
	if x.Type != server.InboundXHTTP || x.Listen != ":2053" || x.Address != "203.0.113.7:2053" || len(x.Path) != 17 {
		t.Errorf("xhttp: %+v", x)
	}
	if s.Type != server.InboundSSH || s.Listen != ":2222" || s.Address != "203.0.113.7:2222" || s.User != "ubuntu" || len(s.Secret) != 32 {
		t.Errorf("ssh: %+v", s)
	}
	if link := linkIn(t, out); link == "" {
		t.Fatal("no link")
	}
	s2, err := server.Open(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s2.UserLink("hemn")
	if err != nil {
		t.Fatal(err)
	}
	// Known by its address and no name, the ways send no name, so none
	// is cut into pieces (core v0.52.0).
	if names, want := sessionsOf(t, link), "tls:whole xhttp:whole ssh"; names != want {
		t.Errorf("the link's ways: %s, not %s", names, want)
	}

	// XHTTP through a CDN: plain HTTP on a port Cloudflare passes on.
	cdn := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", cdn, "-no-tls", "-api", "off", "-xhttp-host", "cdn.example.com"); status != 0 {
		t.Fatalf("init xhttp through a CDN: %d %s", status, stderr)
	}
	f, _ = server.ReadFile(cdn)
	if len(f.Inbounds) != 1 || f.Inbounds[0].Listen != ":8080" || f.Inbounds[0].Host != "cdn.example.com" {
		t.Errorf("xhttp through a CDN: %+v", f.Inbounds)
	}

	// A certificate from files, for every way that has one.
	files := filepath.Join(t.TempDir(), "config.json")
	certPEM, keyPEM, _ := server.MakeSelfCertificate("novra.example", time.Now())
	os.WriteFile(filepath.Join(dir, "le.crt"), certPEM, 0o644)
	os.WriteFile(filepath.Join(dir, "le.key"), keyPEM, 0o600)
	if status, _, stderr := execute("init", "-config", files, "-name", "novra.example", "-api", "off", "-xhttp", "-quic",
		"-certificate", filepath.Join(dir, "le.crt"), "-certificate-key", filepath.Join(dir, "le.key")); status != 0 {
		t.Fatalf("init with a certificate's files: %d %s", status, stderr)
	}
	f, _ = server.ReadFile(files)
	for _, in := range f.Inbounds {
		if in.Certificate != filepath.Join(dir, "le.crt") || in.CertificateKey != filepath.Join(dir, "le.key") {
			t.Errorf("%s: %q %q", in.Type, in.Certificate, in.CertificateKey)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(files), server.SelfCertFile)); err == nil {
		t.Error("a certificate of the server's own was made as well")
	}
	if status, _, _ := execute("init", "-config", filepath.Join(t.TempDir(), "c.json"), "-name", "a.example", "-certificate", "x.crt"); status != 2 {
		t.Error("a certificate without its key")
	}
}

// sessionsOf names the sessions of a link's chains, with the form of their
// handshake.
func sessionsOf(t *testing.T, link string) string {
	t.Helper()
	raw, err := sharelink.Profile(link)
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Chains []struct {
			Session struct {
				Type     string
				Fragment json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range p.Chains {
		name := c.Session.Type
		switch f := string(c.Session.Fragment); {
		case f == "false":
			name += ":whole"
		case f == "true":
			name += ":pieces"
		case strings.Contains(f, "name_only"):
			name += ":sni"
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

// The ways in: listed, a port changed (and the links with it), turned off
// and on, one added on a free port, one removed.
func TestWays(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off", "-tls-listen", ":443", "-quic"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	status, out, stderr := execute("ways", "-config", config)
	if status != 0 || !strings.Contains(out, "tcp :443") || !strings.Contains(out, "udp :443") {
		t.Fatalf("ways: %d %s %s", status, out, stderr)
	}
	port := server.FreePort("tcp", 0)
	if status, out, stderr := execute("ways", "port", "tls", fmt.Sprint(port), "-config", config); status != 0 || !strings.Contains(out, "give them theirs again") {
		t.Fatalf("ways port: %d %s %s", status, out, stderr)
	}
	f, _ := server.ReadFile(config)
	if f.Inbounds[0].Listen != fmt.Sprintf(":%d", port) || f.Inbounds[0].Address != "203.0.113.7" {
		t.Errorf("the port moved: %+v", f.Inbounds[0])
	}
	if status, _, _ := execute("ways", "off", "2", "-config", config); status != 0 {
		t.Fatal("ways off")
	}
	if f, _ := server.ReadFile(config); !f.Inbounds[1].Disabled {
		t.Error("the way is not off")
	}
	execute("ways", "on", "2", "-config", config)
	if status, out, stderr := execute("ways", "add", "ssh", "-config", config); status != 0 || !strings.Contains(out, "Added ssh") {
		t.Fatalf("ways add ssh: %d %s %s", status, out, stderr)
	}
	f, _ = server.ReadFile(config)
	if len(f.Inbounds) != 3 || f.Inbounds[2].Type != server.InboundSSH || f.Inbounds[2].Disabled || f.Inbounds[1].Disabled {
		t.Fatalf("after add: %+v", f.Inbounds)
	}
	if status, _, _ := execute("ways", "add", "vmess", "-config", config); status != 2 {
		t.Error("a way there is no such thing as")
	}
	// XHTTP without TLS: plain web requests, said so in the list.
	plainPort := server.FreePort("tcp", 0)
	if status, out, stderr := execute("ways", "add", "xhttp", "-plain", "-port", fmt.Sprint(plainPort), "-config", config); status != 0 || !strings.Contains(out, "Added xhttp") {
		t.Fatalf("ways add xhttp -plain: %d %s %s", status, out, stderr)
	}
	f, _ = server.ReadFile(config)
	if in := f.Inbounds[3]; !in.Plain || in.Name != "" || in.Certificate != "" || in.Address != fmt.Sprintf("203.0.113.7:%d", plainPort) {
		t.Fatalf("the plain way: %+v", in)
	}
	if _, out, _ := execute("ways", "list", "-config", config); !strings.Contains(out, "(plain HTTP, no TLS)") {
		t.Errorf("the list does not say the way is plain: %s", out)
	}
	if status, _, _ := execute("ways", "add", "tls", "-plain", "-config", config); status == 0 {
		t.Error("a plain TLS way")
	}
	// HTTP/3 as well: the port over UDP too, said in the list; turned
	// off and on again.
	if status, out, stderr := execute("ways", "set", "4", "-http3", "-config", config); status == 0 {
		t.Errorf("HTTP/3 on a plain way: %s %s", out, stderr)
	}
	if status, out, stderr := execute("ways", "add", "xhttp", "-http3", "-config", config); status != 0 {
		t.Fatalf("ways add xhttp -http3: %d %s %s", status, out, stderr)
	}
	f, _ = server.ReadFile(config)
	h3 := f.Inbounds[4]
	if !h3.HTTP3 || h3.Plain {
		t.Fatalf("the way over HTTP/3: %+v", h3)
	}
	if _, out, _ := execute("ways", "list", "-config", config); !strings.Contains(out, "(and HTTP/3)") || !strings.Contains(out, "udp "+h3.Listen) {
		t.Errorf("the list does not say the way offers HTTP/3: %s", out)
	}
	if status, _, stderr := execute("ways", "set", "5", "-http3-first", "dns, stun", "-config", config); status != 0 {
		t.Fatalf("ways set -http3-first: %s", stderr)
	}
	if f, err := server.ReadFile(config); err != nil || !slices.Equal(f.Inbounds[4].HTTP3First, []string{"dns", "stun"}) || !f.Inbounds[4].HTTP3 {
		t.Errorf("what goes first over HTTP/3: %+v, %v", f.Inbounds[4], err)
	}
	if status, _, _ := execute("ways", "set", "5", "-http3-first", "quic", "-config", config); status == 0 {
		t.Error("ways set -http3-first quic was taken")
	}
	if status, _, stderr := execute("ways", "set", "5", "-no-http3", "-config", config); status != 0 {
		t.Fatalf("ways set -no-http3: %s", stderr)
	}
	if f, _ := server.ReadFile(config); f.Inbounds[4].HTTP3 {
		t.Error("-no-http3 left it on")
	}
	// Whether links have clients ask the server itself is for a DNS way alone.
	if status, _, _ := execute("ways", "set", "5", "-no-direct", "-config", config); status == 0 {
		t.Error("-no-direct on a way that is not DNS")
	}
	if status, _, stderr := execute("ways", "del", "5", "-config", config); status != 0 {
		t.Fatalf("ways del 5: %s", stderr)
	}
	// Written into the file: "ways add" looks whether port 53 is free here.
	f, _ = server.ReadFile(config)
	f.Inbounds = append(f.Inbounds, server.Inbound{Type: server.InboundDNS, Listen: "127.0.0.1:5300", Zone: "t.example.test"})
	if err := f.WriteFile(config); err != nil {
		t.Fatal(err)
	}
	for flag, on := range map[string]bool{"-no-direct": false, "-direct": true} {
		if status, _, stderr := execute("ways", "set", "5", flag, "-config", config); status != 0 {
			t.Fatalf("ways set %s: %s", flag, stderr)
		}
		if f, _ := server.ReadFile(config); f.Inbounds[4].Direct == nil || *f.Inbounds[4].Direct != on {
			t.Errorf("after %s: %v", flag, f.Inbounds[4].Direct)
		}
	}
	if status, _, _ := execute("ways", "set", "5", "-direct", "-no-direct", "-config", config); status == 0 {
		t.Error("-direct and -no-direct")
	}
	if status, _, _ := execute("ways", "del", "5", "-config", config); status != 0 {
		t.Fatal("ways del 5, DNS")
	}
	if status, _, _ := execute("ways", "del", "4", "-config", config); status != 0 {
		t.Fatal("ways del 4")
	}
	if status, _, _ := execute("ways", "del", "3", "-config", config); status != 0 {
		t.Fatal("ways del")
	}
	if f, _ := server.ReadFile(config); len(f.Inbounds) != 2 {
		t.Errorf("after del: %+v", f.Inbounds)
	}
	if status, _, stderr := execute("ways", "port", "dns", "53", "-config", config); status == 0 {
		t.Errorf("a way that is not there: %s", stderr)
	}
}

// Routing, in the file: proxies, rules, what everything else does; a proxy
// removed takes its rules with it.
func TestRoutingCommands(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	steps := [][]string{
		{"routing", "outbound", "add", "lightwarp", "-server", "127.0.0.1:1080,127.0.0.1:1081", "-username", "hemn", "-password", "s3cret"},
		{"routing", "outbound", "add", "office", "-type", "http", "-server", "10.0.0.1:3128"},
		{"routing", "rule", "add", "lightwarp", "-domain-suffix", "openai.com,chatgpt.com"},
		{"routing", "rule", "add", "office", "-ip", "10.0.0.0/8"},
		{"routing", "rule", "add", "block", "-domain-suffix", "geosite:category-ads-all", "-at", "1"},
		{"routing", "default", "direct"},
	}
	for _, step := range steps {
		if status, _, stderr := execute(append(step, "-config", config)...); status != 0 {
			t.Fatalf("%v: %d %s", step, status, stderr)
		}
	}
	status, out, _ := execute("routing", "show", "-config", config)
	for _, want := range []string{"lightwarp: socks5 127.0.0.1:1080, 127.0.0.1:1081 (as hemn)", "1. domain geosite:category-ads-all -> block", "2. protocol bittorrent -> block", "3. list private -> block", "4. domain-suffix openai.com,chatgpt.com -> lightwarp", "5. ip 10.0.0.0/8 -> office", "Everything else -> direct"} {
		if status != 0 || !strings.Contains(out, want) {
			t.Errorf("routing show does not say %q:\n%s", want, out)
		}
	}
	if status, _, _ := execute("routing", "rule", "add", "nowhere", "-domain", "x.com", "-config", config); status == 0 {
		t.Error("a rule to an outbound there is not")
	}
	execute("routing", "outbound", "del", "office", "-config", config)
	execute("routing", "rule", "del", "1", "-config", config)
	f, _ := server.ReadFile(config)
	if f.Routing == nil || len(f.Routing.Rules) != 3 || len(f.Routing.Outbounds) != 1 || f.Routing.Rules[2].Outbound != "lightwarp" {
		t.Errorf("after the removals: %+v", f.Routing)
	}
	execute("routing", "clear", "-config", config)
	if f, _ := server.ReadFile(config); !reflect.DeepEqual(f.Routing, server.NewRouting(f.Exit)) {
		t.Errorf("cleared: %+v", f.Routing)
	}
}

// Rules that ask who, balancers and an observatory, in the file; what is written is what
// Xray's form of the same is read as.
func TestRoutingAsXrays(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	do := func(args ...string) string {
		t.Helper()
		status, out, stderr := execute(append(args, "-config", config)...)
		if status != 0 {
			t.Fatalf("%v: %d %s", args, status, stderr)
		}
		return out
	}
	refused := func(says string, args ...string) {
		t.Helper()
		if status, _, stderr := execute(append(args, "-config", config)...); status == 0 || !strings.Contains(stderr, says) {
			t.Errorf("%v: %d %s", args, status, stderr)
		}
	}
	do("routing", "rule", "del", "2")
	do("routing", "rule", "del", "1")
	do("routing", "outbound", "add", "w1", "-server", "127.0.0.1:1080")
	do("routing", "outbound", "add", "w2", "-server", "127.0.0.1:1081")
	refused("an observatory", "routing", "balancer", "add", "w", "-selector", "w", "-strategy", "least_load")
	refused("-selector", "routing", "balancer", "add", "w")
	refused("-burst", "routing", "observatory", "set", "-subject-selector", "w", "-sampling", "3")
	refused("-burst", "routing", "observatory", "set", "-burst", "-subject-selector", "w", "-probe-url", "https://a.example/")
	do("routing", "observatory", "set", "-subject-selector", "w", "-probe-interval", "30s", "-enable-concurrency")
	do("routing", "observatory", "set", "-burst", "-subject-selector", "w", "-interval", "20s", "-sampling", "5")
	do("routing", "balancer", "add", "w", "-selector", "w1,w2", "-strategy", "least_load", "-fallback-tag", "direct", "-expected", "2", "-max-rtt", "1s", "-tolerance", "0.1", "-baseline", "100ms,1s")
	do("routing", "rule", "add", "w", "-domain", "geosite:netflix", "-ip", "!geoip:ir", "-domain-and-ip", "-user", "ali,regexp:^shop-[0-9]{2,3}$", "-source-ip", "192.0.2.0/24",
		"-inbound-tag", "ssh:22", "-attr", "user-agent=curl", "-attr", ":path=^/a=b", "-rule-tag", "the first", "-webhook", "https://hook.example/x", "-webhook-deduplication", "60", "-webhook-header", "X-Key=k")
	refused("-attr NAME=VALUE", "routing", "rule", "add", "w", "-attr", "nothing")
	refused("-webhook URL", "routing", "rule", "add", "w", "-port", "80", "-webhook-deduplication", "5")
	out := do("routing", "show")
	for _, want := range []string{"  w: least_load of w1, w2, or else direct\n", "A burst observatory tries: w\n",
		`  1. "the first": domain geosite:netflix; ip !geoip:ir; domain and ip both; user ali,regexp:^shop-[0-9]{2,3}$; source-ip 192.0.2.0/24; inbound-tag ssh:22; attr :path=^/a=b; attr user-agent=curl (told to a webhook) -> w` + "\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("routing show does not say %q:\n%s", want, out)
		}
	}
	f, err := server.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	xray := filepath.Join(t.TempDir(), "xray.json")
	os.WriteFile(xray, []byte(`{"routing": {"rules": [{"ruleTag": "the first", "domain": ["geosite:netflix"], "ip": ["!geoip:ir"], "user": ["ali", "regexp:^shop-[0-9]{2,3}$"], "sourceIP": ["192.0.2.0/24"],
		"inboundTag": ["ssh:22"], "attrs": {"user-agent": "curl", ":path": "^/a=b"}, "webhook": {"url": "https://hook.example/x", "deduplication": 60, "headers": {"X-Key": "k"}}, "balancerTag": "w"}],
		"balancers": [{"tag": "w", "selector": ["w1", "w2"], "fallbackTag": "direct", "strategy": {"type": "leastLoad", "settings": {"expected": 2, "maxRTT": "1s", "tolerance": 0.1, "baselines": ["100ms", "1s"]}}}],
		"outbounds": [{"tag": "w1", "type": "socks5", "servers": ["127.0.0.1:1080"]}, {"tag": "w2", "type": "socks5", "servers": ["127.0.0.1:1081"]}]},
		"burstObservatory": {"subjectSelector": ["w"], "pingConfig": {"interval": "20s", "sampling": 5}}}`), 0o600)
	do("routing", "set", xray)
	if again, _ := server.ReadFile(config); !reflect.DeepEqual(again.Routing, f.Routing) {
		t.Errorf("as Xray has it: %+v\nwant %+v", again.Routing, f.Routing)
	}
	refused("only a running server", "routing", "observatory")

	// What goes takes with it what sent there.
	do("routing", "outbound", "del", "w1")
	refused("no outbound's tag begins with", "routing", "outbound", "del", "w2")
	do("routing", "balancer", "del", "w")
	do("routing", "observatory", "off")
	if f, _ := server.ReadFile(config); f.Routing == nil || len(f.Routing.Rules)+len(f.Routing.Balancers) != 0 || f.Routing.BurstObservatory != nil || len(f.Routing.Outbounds) != 1 {
		t.Errorf("after the removals: %+v", f.Routing)
	}
}

// BitTorrent and what is not on the internet are blocked by rules that a new server begins
// with: they are shown, taken away and put back as any other. A server that lets into its
// own networks has the first alone, and one that passes all on to another has none.
func TestTheRulesAServerBeginsWith(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	shows := func(want string) {
		t.Helper()
		if status, out, stderr := execute("routing", "show", "-config", config); status != 0 || out != want {
			t.Errorf("routing show: %d %s\n%s; want\n%s", status, stderr, out, want)
		}
	}
	do := func(args ...string) {
		t.Helper()
		if status, _, stderr := execute(append(args, "-config", config)...); status != 0 {
			t.Fatalf("%v: %d %s", args, status, stderr)
		}
	}
	const rules, others = "Rules, the first that fits decides:\n", "Everything else -> direct\n"
	const first = rules + "  1. protocol bittorrent -> block\n  2. list private -> block\n"
	shows(first + others)
	do("routing", "rule", "del", "2")
	shows(rules + "  1. protocol bittorrent -> block\n" + others)
	do("routing", "rule", "del", "1")
	shows("No routing: every destination is reached from this server directly.\n")
	do("routing", "rule", "add", "block", "-port", "25")
	do("routing", "rule", "add", "block", "-protocol", "bittorrent", "-at", "1")
	do("routing", "rule", "add", "block", "-list", "private", "-at", "2")
	shows(first + "  3. port 25 -> block\n" + others)
	do("routing", "clear")
	shows(first + others)

	for _, c := range []struct {
		name  string
		flags []string
		want  *server.Routing
	}{
		{"let into its networks", []string{"-allow-private"}, &server.Routing{Rules: []server.RoutingRule{{Protocol: []string{"bittorrent"}, Outbound: server.OutboundBlock}}}},
		{"a pipe", []string{"-mode", server.ModePipe, "-upstream", "203.0.113.8:443"}, nil},
	} {
		config = filepath.Join(t.TempDir(), "config.json")
		do(append([]string{"init", "-address", "203.0.113.7", "-api", "off"}, c.flags...)...)
		for _, when := range []string{"new", "cleared"} {
			if f, err := server.ReadFile(config); err != nil || !reflect.DeepEqual(f.Routing, c.want) {
				t.Errorf("%s, %s: %+v, %v; want %+v", c.name, when, f.Routing, err, c.want)
			}
			do("routing", "clear")
		}
	}
}

// Names in each form Xray writes them are taken, and a comma in a regular expression is
// a part of it.
func TestFormsOfNames(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	if status, _, stderr := execute("routing", "rule", "add", "block", "-config", config,
		"-domain", `full:a.example.com, keyword:ads,domain:example.org,geosite:netflix,regexp:^cdn[0-9]{1,3}\.example\.net$`,
		"-domain-suffix", "example.com,regexp:^(a|b){2,}$"); status != 0 {
		t.Fatalf("%d %s", status, stderr)
	}
	f, _ := server.ReadFile(config)
	want := []string{"full:a.example.com", "keyword:ads", "domain:example.org", "geosite:netflix", `regexp:^cdn[0-9]{1,3}\.example\.net$`, "regexp:^(a|b){2,}$"}
	if r := f.Routing.Rules[2]; !slices.Equal(r.Domain, want) || !slices.Equal(r.DomainSuffix, []string{"example.com"}) {
		t.Errorf("the rule: %+v", r)
	}
	if status, _, stderr := execute("routing", "rule", "add", "block", "-config", config, "-domain", "regexp:("); status == 0 || !strings.Contains(stderr, "regexp:(") {
		t.Errorf("an expression that cannot be read: %d %s", status, stderr)
	}
}

// Whether UDP datagrams may leave in fragments, in the file of a server that does not run,
// and through the API of one that does.
func TestUDPFragmentationCommand(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	api := fmt.Sprintf("127.0.0.1:%d", server.FreePort("tcp", 0))
	tlsPort := server.FreePort("tcp", 0)
	if status, _, stderr := execute("init", "-config", config, "-address", fmt.Sprintf("127.0.0.1:%d", tlsPort), "-tls-listen", fmt.Sprintf("127.0.0.1:%d", tlsPort), "-api", api); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	says := func(want, inFile string, args ...string) {
		t.Helper()
		status, out, stderr := execute(append([]string{"udp-fragmentation", "-config", config}, args...)...)
		if status != 0 || !strings.HasPrefix(out, "UDP fragmentation: "+want) {
			t.Errorf("%v: %d %s\n%s", args, status, stderr, out)
		}
		if f, err := server.ReadFile(config); err != nil || f.UDPFragmentation != inFile {
			t.Errorf("%v: the file: %v, %q", args, err, f.UDPFragmentation)
		}
	}
	says("allowed.", "")
	says("never.", "never", "never")
	says("never.", "never")
	s, err := server.Open(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for range 100 {
		if c, _ := runningAPI(ctx, config, s.File()); c != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	says("never.", "never")
	says("allowed.", "", "allow")
	if got := s.UDPFragmentation().UDPFragmentation; got != server.UDPFragmentsAllow {
		t.Errorf("the running server: %q", got)
	}
	says("never.", "never", "never")
	if got := s.UDPFragmentation().UDPFragmentation; got != server.UDPFragmentsNever {
		t.Errorf("the running server: %q", got)
	}
	if status, _, _ := execute("udp-fragmentation", "sometimes", "-config", config); status != 2 {
		t.Errorf("a word of no meaning: %d", status)
	}
}

// The running server's routing changes through its API, and the server
// takes it at once.
func TestRoutingThroughTheAPI(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	api := fmt.Sprintf("127.0.0.1:%d", server.FreePort("tcp", 0))
	tlsPort := server.FreePort("tcp", 0)
	if status, _, stderr := execute("init", "-config", config, "-address", fmt.Sprintf("127.0.0.1:%d", tlsPort), "-tls-listen", fmt.Sprintf("127.0.0.1:%d", tlsPort), "-api", api); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	s, err := server.Open(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for range 100 {
		if c, _ := runningAPI(ctx, config, s.File()); c != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status, _, stderr := execute("routing", "default", "block", "-config", config); status != 0 || strings.Contains(stderr, "reload") {
		t.Fatalf("routing default: %d %s", status, stderr)
	}
	if r := s.Routing(); r.Default != "block" {
		t.Errorf("the running server's routing: %+v", r)
	}

	// It tries the proxies it is told to, and says how they do.
	if _, out, _ := execute("routing", "observatory", "-config", config); !strings.Contains(out, "No observatory") {
		t.Errorf("with none: %s", out)
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer page.Close()
	for _, step := range [][]string{
		{"routing", "outbound", "add", "gone", "-server", fmt.Sprintf("127.0.0.1:%d", server.FreePort("tcp", 0))},
		{"routing", "observatory", "set", "-subject-selector", "gone,direct", "-probe-url", page.URL},
		{"routing", "balancer", "add", "best", "-selector", "gone,direct", "-strategy", "least_ping"},
		{"routing", "balancer", "add", "dead", "-selector", "gone", "-fallback-tag", "block"},
	} {
		if status, _, stderr := execute(append(step, "-config", config)...); status != 0 {
			t.Fatalf("%v: %d %s", step, status, stderr)
		}
	}
	var out string
	for range 100 {
		if _, out, _ = execute("routing", "observatory", "-config", config); !strings.Contains(out, "not tried yet") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, want := range []string{"direct: answers in ", "gone: does not answer (", "balancer best: direct\n", "balancer dead: none of its proxies will do; connections go to block\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("routing observatory does not say %q:\n%s", want, out)
		}
	}
	if status, out, _ := execute("routing", "observatory", "-json", "-config", config); status != 0 || !strings.Contains(out, `"kind": "observatory"`) {
		t.Errorf("as JSON: %d %s", status, out)
	}
}

// A certificate is put in the configuration for the ways that have one, and
// the API; plain HTTP from a CDN keeps none.
func TestUseCertificate(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-xhttp", "-cdn-host", "cdn.example.com", "-quic"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	execute("panel", "-config", config, "-listen", fmt.Sprint(server.FreePort("tcp", 0)))
	c := certs.Certificate{Name: "novra.example", CertFile: "/etc/novra-server/certs/novra.example/cert.pem", KeyFile: "/etc/novra-server/certs/novra.example/key.pem"}
	var out strings.Builder
	if err := useCertificate(config, c, "all", &out); err != nil {
		t.Fatal(err)
	}
	f, _ := server.ReadFile(config)
	for _, in := range f.Inbounds {
		has := in.Certificate == c.CertFile
		if has == (in.Type == server.InboundCDN) {
			t.Errorf("%s: %q", in.Type, in.Certificate)
		}
	}
	if f.Inbounds[0].Name != "novra.example" || f.API.Certificate != c.CertFile {
		t.Errorf("tls's name, the API: %q %+v", f.Inbounds[0].Name, f.API)
	}
	if !strings.Contains(out.String(), "tls, xhttp, quic, api") {
		t.Errorf("what it says: %s", out.String())
	}
	if status, out, _ := execute("cert", "list", "-config", config); status != 0 || !strings.Contains(out, "No certificates") {
		t.Errorf("cert list: %d %s", status, out)
	}
	if status, _, _ := execute("cert", "get", "localhost", "-config", config); status != 2 {
		t.Error("a name that is not a domain")
	}
}

// The menu: users, ways and routing by number, as people use it from a
// phone.
func TestMenu(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off", "-user", "hemn"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	input := strings.Join([]string{
		"1", "2", "ali", "50GB", "30", "2", // users: add ali, 2 devices
		"1", "0", // list, back
		"2", "3", "ssh", "", // ways: add ssh on a free port
		"0",
		"3", "2", "lightwarp", "socks5", "127.0.0.1:1080", "", // routing: a proxy
		"3", "lightwarp", "openai.com", "", "", "", "", "", "ali", // a rule, for one user
		"7", "best", "light", "least_ping", "direct", // a balancer, which needs the proxies tried
		"6", "best",
		"1", "0", // show, back
		"9", // not on the list
		"0",
	}, "\n") + "\n"
	var out, errOut strings.Builder
	var ran []string
	m := &menu{ctx: context.Background(), in: bufio.NewReader(strings.NewReader(input)), out: &out, errOut: &errOut, config: config,
		runCommandLine: func(name string, args ...string) error { ran = append(ran, name); return nil }}
	if err := m.run(); err != nil {
		t.Fatal(err)
	}
	f, _ := server.ReadFile(config)
	if u, ok := f.User("ali"); !ok || u.Devices != 2 {
		t.Errorf("ali was not added:\n%s\n%s", out.String(), errOut.String())
	}
	if len(f.Inbounds) != 2 || f.Inbounds[1].Type != server.InboundSSH {
		t.Errorf("the ssh way was not added: %+v", f.Inbounds)
	}
	if f.Routing == nil || len(f.Routing.Rules) != 3 || f.Routing.Rules[2].DomainSuffix[0] != "openai.com" {
		t.Errorf("the routing: %+v\n%s", f.Routing, errOut.String())
	}
	if r := f.Routing; len(r.Balancers) != 1 || r.Balancers[0].Strategy.Type != server.StrategyLeastPing || r.Balancers[0].FallbackTag != "direct" || r.Default != "best" ||
		r.Observatory == nil || !slices.Equal(r.Observatory.SubjectSelector, []string{"light"}) {
		t.Errorf("the balancer: %+v\n%s", r, errOut.String())
	}
	for _, want := range []string{"Give a number from the list.", "domain-suffix openai.com; user ali -> lightwarp", "best: least_ping of light, or else direct"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the menu did not say %q", want)
		}
	}
	if len(ran) != 0 {
		t.Errorf("ran %v without systemd", ran)
	}
}

// A server with no way in and no user: its ways are added through its
// API, and serve at once; a user added before has a link once there is a
// way.
func TestABareServer(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, _ := execute("init", "-bare", "-config", config, "-api", "127.0.0.1:1"); status != 2 {
		t.Error("-bare with no address")
	}
	if status, _, _ := execute("init", "-bare", "-config", config, "-address", "127.0.0.1", "-quic"); status != 2 {
		t.Error("-bare with a way")
	}
	if status, _, _ := execute("init", "-bare", "-config", config, "-address", "127.0.0.1", "-api", "off"); status != 2 {
		t.Error("-bare with no API")
	}
	api := fmt.Sprintf("127.0.0.1:%d", server.FreePort("tcp", 0))
	if status, out, stderr := execute("init", "-bare", "-config", config, "-address", "127.0.0.1", "-api", api); status != 0 || !strings.Contains(out, "no way in") {
		t.Fatalf("init -bare: %d %s %s", status, out, stderr)
	}
	f, err := server.ReadFile(config)
	if err != nil || len(f.Inbounds) != 0 || len(f.Users) != 0 || f.Address != "127.0.0.1" || f.API == nil {
		t.Fatalf("the bare file: %+v %v", f, err)
	}
	s, err := server.Open(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if c, _ := runningAPI(ctx, config, s.File()); c != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the API did not answer")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status, out, _ := execute("ways", "-config", config); status != 0 || !strings.Contains(out, "No way in yet") {
		t.Fatalf("ways of a bare server: %d %s", status, out)
	}
	if status, out, stderr := execute("user", "add", "bob", "-config", config); status != 0 || !strings.Contains(out, "none yet") {
		t.Fatalf("a user before a way: %d %s %s", status, out, stderr)
	}
	port := server.FreePort("tcp", 0)
	status, out, stderr := execute("ways", "add", "tls", "-port", fmt.Sprint(port), "-config", config)
	if status != 0 || !strings.Contains(out, "takes effect now") {
		t.Fatalf("ways add through the API: %d %s %s", status, out, stderr)
	}
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err != nil {
		t.Fatalf("the way added does not listen: %v", err)
	} else {
		c.Close()
	}
	if status, out, _ := execute("ways", "check", "-config", config); status != 0 {
		t.Fatalf("ways check: %d %s", status, out)
	}
	if status, out, _ := execute("user", "show", "bob", "-config", config); status != 0 || !strings.Contains(out, "novra://") {
		t.Fatalf("bob's link once there is a way: %d %s", status, out)
	}
	if status, out, _ := execute("ways", "-config", config); status != 0 || !strings.Contains(out, "serving") {
		t.Fatalf("ways: %d %s", status, out)
	}
	if status, out, stderr := execute("ways", "add", "ssh", "-config", config); status != 0 || !strings.Contains(out, "Added ssh") {
		t.Fatalf("ways add ssh: %d %s %s", status, out, stderr)
	}
	if status, out, stderr := execute("ways", "del", "2", "-config", config); status != 0 || !strings.Contains(out, "Removed way 2") {
		t.Fatalf("ways del: %d %s %s", status, out, stderr)
	}
}

// A way changed whole, the address set for every way, and a user's
// devices, in the file of a server that is not running.
func TestWaysSetAndDevices(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off", "-tls-listen", ":8443", "-ssh", "-ssh-listen", ":2222"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	if status, out, stderr := execute("ways", "set", "1", "-name", "vpn.example.org", "-forms", "whole,sni", "-config", config); status != 0 || !strings.Contains(out, "Changed way 1") {
		t.Fatalf("ways set: %d %s %s", status, out, stderr)
	}
	f, _ := server.ReadFile(config)
	if f.Inbounds[0].Name != "vpn.example.org" || len(f.Inbounds[0].Forms) != 2 {
		t.Fatalf("the way after: %+v", f.Inbounds[0])
	}
	if status, _, _ := execute("ways", "set", "1", "-config", config); status != 2 {
		t.Error("ways set with nothing to change")
	}
	if status, _, _ := execute("ways", "set", "1", "-name", "203.0.113.9", "-config", config); status == 0 {
		t.Error("a TLS name that is an address")
	}
	secret := f.Inbounds[1].Secret
	if status, _, stderr := execute("ways", "set", "ssh", "-new-secret", "-config", config); status != 0 {
		t.Fatalf("a new secret: %s", stderr)
	}
	if f, _ := server.ReadFile(config); f.Inbounds[1].Secret == secret || f.Inbounds[1].Secret == "" {
		t.Error("the SSH way's password did not change")
	}
	if status, out, stderr := execute("ways", "address", "vpn.example.org", "-ways", "-config", config); status != 0 || !strings.Contains(out, "Every way") {
		t.Fatalf("ways address -ways: %d %s %s", status, out, stderr)
	}
	f, _ = server.ReadFile(config)
	if f.Address != "vpn.example.org" || f.Inbounds[0].Address != "vpn.example.org:8443" || f.Inbounds[1].Address != "vpn.example.org:2222" {
		t.Fatalf("the addresses: %s %s %s", f.Address, f.Inbounds[0].Address, f.Inbounds[1].Address)
	}
	if status, out, stderr := execute("user", "add", "ali", "-devices", "2", "-config", config); status != 0 || !strings.Contains(out, "devices:  2 at once, 0 connected") {
		t.Fatalf("user add -devices: %d %s %s", status, out, stderr)
	}
	if status, out, _ := execute("user", "list", "-config", config); status != 0 || !strings.Contains(out, "0/2") {
		t.Fatalf("user list: %s", out)
	}
	if status, _, _ := execute("user", "set", "ali", "-devices", "0", "-config", config); status != 0 {
		t.Fatal("user set -devices")
	}
	if f, _ := server.ReadFile(config); f.Users[0].Devices != 0 {
		t.Error("the devices did not change")
	}
}

// The scrambled way, there only when added: on a port at random, its secret
// in the link, and given a new one.
func TestScrambledWay(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-no-tls", "-user", "hemn", "-api", "off", "-ssh", "-ssh-listen", ":2222")
	if status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	if status, out, stderr := execute("ways", "add", "scrambled", "-config", config); status != 0 || !strings.Contains(out, "Added scrambled on tcp :") {
		t.Fatalf("ways add scrambled: %d %s %s", status, out, stderr)
	}
	f, err := server.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	w := f.Inbounds[1]
	if w.Type != server.InboundScrambled || w.Listen == "" || w.Secret == "" || w.Address != "203.0.113.7"+w.Listen {
		t.Errorf("scrambled: %+v", w)
	}
	status, out, stderr := execute("user", "show", "hemn", "-config", config)
	if status != 0 {
		t.Fatalf("user show: %d %s", status, stderr)
	}
	if names := sessionsOf(t, linkIn(t, out)); names != "ssh scrambled" {
		t.Errorf("the link's ways: %s", names)
	}
	if status, _, stderr := execute("ways", "set", "2", "-new-secret", "-config", config); status != 0 {
		t.Fatalf("ways set -new-secret: %d %s", status, stderr)
	}
	f, _ = server.ReadFile(config)
	if s := f.Inbounds[1].Secret; s == "" || s == w.Secret {
		t.Error("no new secret")
	}
	// Its second form is a way of its own in the link, once asked for.
	if status, _, stderr := execute("ways", "set", "2", "-forms", "whole,uneven", "-config", config); status != 0 {
		t.Fatalf("ways set -forms: %d %s", status, stderr)
	}
	if _, out, _ := execute("user", "show", "hemn", "-config", config); sessionsOf(t, linkIn(t, out)) != "ssh scrambled scrambled" {
		t.Errorf("the link's ways in both forms: %s", sessionsOf(t, linkIn(t, out)))
	}
	if status, _, _ := execute("ways", "set", "2", "-forms", "stun", "-config", config); status == 0 {
		t.Error("a form of QUIC's was taken")
	}
}

// The WebRTC way, as init writes it and ways add adds it: on UDP 7882,
// with an ICE name and password, its certificate beside the file and its
// fingerprint in the link.
func TestWebRTCWay(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	status, out, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-no-tls", "-user", "hemn", "-api", "off", "-webrtc")
	if status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	f, err := server.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Inbounds) != 1 {
		t.Fatalf("the ways: %+v", f.Inbounds)
	}
	w := f.Inbounds[0]
	if w.Type != server.InboundWebRTC || w.Listen != ":7882" || w.Address != "203.0.113.7:7882" || len(w.User) != 4 || len(w.Secret) != 24 {
		t.Errorf("webrtc: %+v", w)
	}
	if names := sessionsOf(t, linkIn(t, out)); names != "webrtc" {
		t.Errorf("the link's ways: %s", names)
	}
	if _, err := os.Stat(filepath.Join(dir, server.WebRTCCertificateFile)); err != nil {
		t.Errorf("the certificate: %v", err)
	}

	// Another, added on a free port, and given a new name and password.
	if status, out, stderr := execute("ways", "add", "webrtc", "-config", config); status != 0 || !strings.Contains(out, "Added webrtc on udp :10000") {
		t.Fatalf("ways add webrtc: %d %s %s", status, out, stderr)
	}
	f, _ = server.ReadFile(config)
	before := f.Inbounds[1]
	if status, out, stderr := execute("ways", "set", "2", "-new-secret", "-config", config); status != 0 {
		t.Fatalf("ways set -new-secret: %d %s %s", status, out, stderr)
	}
	f, _ = server.ReadFile(config)
	if after := f.Inbounds[1]; after.User == before.User || after.Secret == before.Secret || len(after.Secret) != 24 {
		t.Errorf("a new name and password: %+v, then %+v", before, after)
	}
}

// A TURN way, and a WebRTC way that goes through it, as ways relay adds
// and takes away the relay.
func TestTURNAndRelays(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-no-tls", "-user", "hemn", "-api", "off", "-webrtc"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	if status, out, stderr := execute("ways", "add", "turn", "-peers", "198.51.100.7", "-config", config); status != 0 || !strings.Contains(out, "Added turn on udp :3478, tcp :3478") {
		t.Fatalf("ways add turn: %d %s %s", status, out, stderr)
	}
	f, _ := server.ReadFile(config)
	if tu := f.Inbounds[1]; tu.Type != server.InboundTURN || tu.Address != "203.0.113.7:3478" || len(tu.Secret) != 32 || strings.Join(tu.Peers, ",") != "198.51.100.7" {
		t.Errorf("turn: %+v", tu)
	}
	for _, args := range [][]string{
		{"ways", "relay", "1", "add", "own"},
		{"ways", "relay", "1", "add", "-urls", "turn:relay.example:3478?transport=udp", "-username", "u", "-credential", "c"},
		{"ways", "relay", "1", "add", "-cloudflare-key", "k", "-cloudflare-token", "t"},
		{"ways", "relay", "1", "del", "3"},
	} {
		if status, out, stderr := execute(append(args, "-config", config)...); status != 0 {
			t.Fatalf("%v: %d %s %s", args, status, out, stderr)
		}
	}
	status, out, _ := execute("ways", "relay", "1", "-config", config)
	if status != 0 || !strings.Contains(out, "1  this server's own TURN way") || !strings.Contains(out, "2  turn:relay.example:3478?transport=udp (as u)") || strings.Contains(out, "Cloudflare") {
		t.Errorf("ways relay 1: %d %s", status, out)
	}
	s, err := server.Open(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.UserLink("hemn")
	if err != nil {
		t.Fatal(err)
	}
	if names := sessionsOf(t, link); names != "webrtc webrtc webrtc" {
		t.Errorf("the link's ways: %s", names)
	}
	if status, _, stderr := execute("ways", "relay", "2", "add", "own", "-config", config); status == 0 || !strings.Contains(stderr, "relays are for WebRTC ways") {
		t.Errorf("a relay for a TURN way: %d %s", status, stderr)
	}
}

// TestMenuEndsAtCtrlC: Ctrl+C ends ctx alone; the menu, waiting for a line
// from a terminal that gives none, closes at once.
func TestMenuEndsAtCtrlC(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	never, _ := io.Pipe() // a terminal no one types into
	var out, errOut strings.Builder
	m := &menu{ctx: ctx, in: bufio.NewReader(never), out: &out, errOut: &errOut, config: config,
		runCommandLine: func(string, ...string) error { return nil }}
	ended := make(chan error, 1)
	go func() { ended <- m.run() }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the menu did not close at Ctrl+C")
	}
}

func TestLineFromGivesUpAtCtrlC(t *testing.T) {
	r, w := io.Pipe()
	go func() { _, _ = w.Write([]byte("yes\n")) }()
	if line, err := lineFrom(context.Background(), bufio.NewReader(r)); err != nil || line != "yes\n" {
		t.Fatalf("a line: %q %v", line, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	if _, err := lineFrom(ctx, bufio.NewReader(r)); err == nil || time.Since(start) > time.Second {
		t.Fatalf("no line, Ctrl+C: %v after %v", err, time.Since(start))
	}
	if _, err := allFrom(ctx, r); err == nil {
		t.Fatal("allFrom read on after Ctrl+C")
	}
}
