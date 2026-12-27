// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iprodev/novracore/server"
)

// When an SSH way is closed to an address, and for how long, is set as the way's other settings
// are; no link says it, so nobody is told to give links again.
func TestWaysSetBlocking(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-ssh", "-user", "hemn", "-api", "off"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	set := func(args ...string) (int, string, string) {
		return execute(append([]string{"ways", "set", "ssh", "-config", config}, args...)...)
	}
	in := func() server.Inbound {
		t.Helper()
		f, err := server.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range f.Inbounds {
			if in.Type == server.InboundSSH {
				return in
			}
		}
		t.Fatal("no SSH way")
		return server.Inbound{}
	}
	if raw, _ := json.Marshal(in()); strings.Contains(string(raw), "block_") {
		t.Errorf("what is usual is written: %s", raw)
	}
	status, out, stderr := set("-block-after", "5", "-block-for", "600")
	if status != 0 || strings.Contains(out, "links") {
		t.Errorf("set: %d %q %s", status, out, stderr)
	}
	if w := in(); w.BlockAfter != 5 || w.BlockFor != 600 {
		t.Errorf("the file: %d, %d", w.BlockAfter, w.BlockFor)
	}
	if status, _, _ := set("-block-after", "-1"); status != 0 || in().BlockAfter != -1 || in().BlockFor != 600 {
		t.Errorf("never: %d, %+v", status, in())
	}
	if status, out, _ := set("-block-after", "0", "-block-for", "0", "-banner", "SSH-2.0-OpenSSH_9.9"); status != 0 || in().BlockAfter != 0 || in().BlockFor != 0 || !strings.Contains(out, "links") {
		t.Errorf("the usual: %d %q", status, out)
	}
	for _, bad := range [][]string{{"-block-after", "-2"}, {"-block-after", "many"}, {"-block-for", "-5"}} {
		if status, _, _ := set(bad...); status == 0 {
			t.Errorf("taken: %v", bad)
		}
	}
	// How many connections a device may have over the way is no link's either.
	if status, out, stderr := set("-device-connections", "16"); status != 0 || strings.Contains(out, "links") || in().DeviceConnections != 16 {
		t.Errorf("a bound: %d %q %s", status, out, stderr)
	}
	if status, _, _ := set("-device-connections", "0"); status != 0 || in().DeviceConnections != 0 {
		t.Errorf("any number: %d, %+v", status, in())
	}
	for _, bad := range []string{"1", "-2", "1001", "many"} {
		if status, _, _ := set("-device-connections", bad); status == 0 {
			t.Errorf("taken: %s", bad)
		}
	}
	if status, _, stderr := execute("ways", "set", "tls", "-config", config, "-block-after", "3"); status == 0 || !strings.Contains(stderr, "SSH") {
		t.Errorf("on a TLS way: %d %s", status, stderr)
	}
}
