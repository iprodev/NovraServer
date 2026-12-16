// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/iprodev/novracore/server"
)

// join sends the panel the line it would be pasted, to the address it
// gave, trusting its certificate by the pin there; what the panel answers
// is said, a refusal too. update-done writes how an update went beside the
// file.
func TestJoinAndUpdateDone(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-tls-listen", "127.0.0.1:0",
		"-state", filepath.Join(dir, "state.json"), "-api", "127.0.0.1:"+port); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	// As the installer does before it starts the server.
	if status, _, stderr := execute("panel", "-config", config, "-listen", port); status != 0 {
		t.Fatalf("panel: %s", stderr)
	}

	var got struct{ Line, Name string }
	refuse := ""
	panel := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/s3cret/join/tok" || r.Header.Get("X-Novra-Panel") != "1" {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		if refuse != "" {
			w.WriteHeader(http.StatusBadGateway)
			json.NewEncoder(w).Encode(map[string]string{"error": refuse})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"id": "s1", "name": got.Name})
	}))
	defer panel.Close()
	sum := sha256.Sum256(panel.Certificate().RawSubjectPublicKeyInfo)
	address := panel.URL + "/s3cret/join/tok#pin=" + hex.EncodeToString(sum[:])

	status, out, stderr := execute("join", address, "-config", config, "-name", "Helsinki")
	if status != 0 || !strings.Contains(out, "in the panel now, as Helsinki") {
		t.Fatalf("join: %d %s %s", status, out, stderr)
	}
	u, err := url.Parse(got.Line)
	f, _ := server.ReadFile(config)
	if err != nil || u.Scheme != PanelScheme || u.Host != "203.0.113.7:"+port || u.Query().Get("token") != f.API.Token || got.Name != "Helsinki" {
		t.Errorf("what the panel was sent: %+v", got)
	}

	refuse = "this server's API at 203.0.113.7:" + port + " does not answer: open TCP port " + port
	if status, _, stderr := execute("join", address, "-config", config); status == 0 || !strings.Contains(stderr, "open TCP port "+port) {
		t.Errorf("a refusal: %d %s", status, stderr)
	}
	// Another pin: not sent.
	got.Line = ""
	if status, _, _ := execute("join", panel.URL+"/s3cret/join/tok#pin="+strings.Repeat("ab", 32), "-config", config); status == 0 || got.Line != "" {
		t.Errorf("a panel that is not the one pinned was sent the line")
	}
	// The pin of the certificate whole does too.
	whole := sha256.Sum256(panel.Certificate().Raw)
	refuse = ""
	if status, out, stderr := execute("join", panel.URL+"/s3cret/join/tok#pin="+hex.EncodeToString(whole[:]), "-config", config); status != 0 {
		t.Errorf("pinned by the certificate whole: %d %s %s", status, out, stderr)
	}
	if status, _, _ := execute("join", "http://example.com/join/x", "-config", config); status == 0 {
		t.Errorf("a plain address taken")
	}

	log := filepath.Join(dir, "log")
	os.WriteFile(log, []byte(strings.Repeat("x", 5000)+"the end\n"), 0o600)
	if status, _, stderr := execute("update-done", "-config", config, "-ok", "-version", "v0.27.0", "-log", log); status != 0 {
		t.Fatalf("update-done: %s", stderr)
	}
	var r server.UpdateResult
	raw, _ := os.ReadFile(filepath.Join(dir, server.UpdateResultFile))
	if json.Unmarshal(raw, &r) != nil || !r.OK || r.Version != "v0.27.0" || !strings.HasSuffix(r.Log, "the end\n") || len(r.Log) > 4000 {
		t.Errorf("the result: %s", raw)
	}
	// LightWarp's, beside it.
	if status, _, stderr := execute("update-done", "-config", config, "-what", "lightwarp", "-version", "lightwarp v1.4.0", "-log", log); status != 0 {
		t.Fatalf("update-done -what lightwarp: %s", stderr)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, server.LightWarpResultFile))
	r = server.UpdateResult{}
	if json.Unmarshal(raw, &r) != nil || r.OK || r.Version != "lightwarp v1.4.0" {
		t.Errorf("LightWarp's result: %s", raw)
	}
	if status, _, _ := execute("update-done", "-config", config, "-what", "other"); status == 0 {
		t.Error("-what other taken")
	}
}
