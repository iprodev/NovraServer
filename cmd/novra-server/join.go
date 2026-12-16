// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// joinCmd hands this server to a NovraPanel: the panel gave a one-time
// address (Add server, in the panel), and is sent the line it would
// otherwise be pasted: where the API is, its token and its pin. The panel
// reaches the server through it before it answers, so that what it says
// is how things stand: added, or why not.
func joinCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("join")
	config := fs.String("config", server.DefaultFile, "")
	name := fs.String("name", "", "")
	address := fs.String("address", "", "")
	given := fs.String("line", "", "")
	if err := cli.Parse(fs, namesFirst(args, 1), 1, 1, "the address the panel gave (https://…/join/…)"); err != nil {
		return err
	}
	u, pin, err := joinAddress(fs.Arg(0))
	if err != nil {
		return err
	}
	// The line, as panel prints it (the API made ready for a panel where
	// it is not yet), or as it was given.
	var line, notes bytes.Buffer
	if *given != "" {
		if !strings.HasPrefix(*given, PanelScheme+"://") {
			return fmt.Errorf("%w: -line takes what novra-server panel printed (%s://…)", errUsage, PanelScheme)
		}
		line.WriteString(*given)
	} else {
		pargs := []string{"-config", *config}
		if *address != "" {
			pargs = append(pargs, "-address", *address)
		}
		if err := panelCmd(ctx, pargs, &line, &notes); err != nil {
			return err
		}
		if strings.Contains(notes.String(), "The management API now listens on") {
			return fmt.Errorf("the management API was just made ready for a panel: restart the server (systemctl restart novra-server) and run this again")
		}
	}
	if *name == "" {
		*name, _ = os.Hostname()
	}
	body, _ := json.Marshal(map[string]string{"line": strings.TrimSpace(line.String()), "name": *name})
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Novra-Panel", "1")
	resp, err := joinClient(pin).Do(req)
	if err != nil {
		return fmt.Errorf("the panel could not be reached at %s: %w", hostOfURL(u), err)
	}
	defer resp.Body.Close()
	var answer struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Error string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	json.Unmarshal(raw, &answer)
	if resp.StatusCode != http.StatusOK {
		why := answer.Error
		if why == "" {
			why = resp.Status
		}
		return fmt.Errorf("the panel did not take this server: %s", why)
	}
	fmt.Fprintf(stdout, "This server is in the panel now, as %s.\n", answer.Name)
	return nil
}

// joinAddress reads what the panel gave: its address, and the pin of its
// certificate after #pin= where it has one of its own.
func joinAddress(s string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "https" || u.Host == "" || !strings.Contains(u.Path, "/join/") {
		return "", "", fmt.Errorf("%w: %q is not an address a panel gives to join it (https://…/join/…)", errUsage, s)
	}
	pin := ""
	if p, ok := strings.CutPrefix(u.Fragment, "pin="); ok {
		pin = strings.ToLower(p)
		if b, err := hex.DecodeString(pin); err != nil || len(b) != sha256.Size {
			return "", "", fmt.Errorf("%w: the pin in the panel's address is not one", errUsage)
		}
	}
	u.Fragment = ""
	return u.String(), pin, nil
}

// joinClient trusts the panel's certificate by its pin (the SHA-256 of its
// key), or, with none, as browsers do.
func joinClient(pin string) *http.Client {
	if pin == "" {
		return &http.Client{Timeout: 90 * time.Second}
	}
	return &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, // the pin is checked instead
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("no certificate")
			}
			// The pin is of its key, or of the certificate whole, as
			// the panel gives its customers' pages.
			key := sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)
			whole := sha256.Sum256(cs.PeerCertificates[0].Raw)
			if hex.EncodeToString(key[:]) == pin || hex.EncodeToString(whole[:]) == pin {
				return nil
			}
			// Not the one pinned: one browsers take does, as when the
			// panel got one from Let's Encrypt since.
			inter := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			if _, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{DNSName: cs.ServerName, Intermediates: inter}); err != nil {
				return errors.New("the panel's certificate is not the one its address names")
			}
			return nil
		},
	}}}
}

func hostOfURL(s string) string {
	if u, err := url.Parse(s); err == nil {
		return u.Host
	}
	return s
}

// updateDoneCmd writes how an update went, for the API to tell the panel:
// the watcher the installer sets up runs it, as root, when it is done.
func updateDoneCmd(args []string) error {
	fs := newFlags("update-done")
	config := fs.String("config", server.DefaultFile, "")
	ok := fs.Bool("ok", false, "")
	ver := fs.String("version", "", "")
	logFile := fs.String("log", "", "")
	what := fs.String("what", "", "")
	if err := parse(fs, args); err != nil {
		return err
	}
	r := server.UpdateResult{At: time.Now().UTC(), OK: *ok, Version: *ver}
	if *logFile != "" {
		if b, err := os.ReadFile(*logFile); err == nil {
			// The end of it: what went wrong is said last.
			if len(b) > 4000 {
				b = b[len(b)-4000:]
			}
			r.Log = string(b)
		}
	}
	raw, _ := json.MarshalIndent(r, "", "  ")
	name := server.UpdateResultFile
	switch *what {
	case "":
	case "lightwarp": // LightWarp installed or removed
		name = server.LightWarpResultFile
	default:
		return fmt.Errorf("update-done: -what: lightwarp, or nothing")
	}
	path := filepath.Join(filepath.Dir(*config), name)
	if err := os.WriteFile(path+".new", append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
