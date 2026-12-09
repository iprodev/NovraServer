// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		{"-stealth"}, {"-record", "AAAA"}, {"-protocol", "dnstt"}, {"-exit", "socks5"}, {"-name", "Mine"},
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
