// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// PanelScheme is the scheme of the line a panel is given: where the
// server's management API is, its token and its certificate's pin.
const PanelScheme = "novra-api"

// panelCmd lets a NovraPanel manage this server: the management API on an
// address the panel reaches, over HTTPS with a certificate of its own, and
// the line that tells the panel where it is and how to trust it.
func panelCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("panel")
	config := fs.String("config", server.DefaultFile, "")
	listen := fs.String("listen", "", "")
	address := fs.String("address", "", "")
	off := fs.Bool("off", false, "")
	if err := parse(fs, args); err != nil {
		return err
	}
	f, err := server.ReadFile(*config)
	if err != nil {
		return err
	}
	if *off {
		if f.API == nil || !f.API.TLS {
			fmt.Fprintln(stdout, "No panel manages this server.")
			return nil
		}
		_, port, _ := net.SplitHostPort(f.API.Listen)
		f.API.Listen, f.API.TLS = net.JoinHostPort("127.0.0.1", port), false
		f.API.Token = server.NewToken() // what the panel knew is no more
		if err := f.WriteFile(*config); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The management API is on the loopback again, with a new token: no panel reaches it.")
		fmt.Fprintln(stdout, restartNote)
		return nil
	}

	changed := false
	if f.API == nil {
		f.API = &server.API{Listen: defaultAPI, Token: server.NewToken()}
		changed = true
	}
	want := f.API.Listen
	if *listen != "" {
		if want, err = panelListen(*listen); err != nil {
			return err
		}
	} else if host, port, err := net.SplitHostPort(want); err == nil && isLoopback(host) {
		want = net.JoinHostPort("", port) // every address: the panel is elsewhere
	}
	if want != f.API.Listen || !f.API.TLS {
		f.API.Listen, f.API.TLS = want, true
		changed = true
	}
	if changed {
		if err := f.WriteFile(*config); err != nil {
			return err
		}
	}

	dir := filepath.Dir(*config)
	certFile := apiCertFile(*config, f.API)
	if _, err := os.Stat(certFile); errors.Is(err, os.ErrNotExist) && f.API.Certificate == "" {
		if _, _, err := server.APICertificate(dir); err != nil {
			return fmt.Errorf("the API's certificate: %w", err)
		}
		sameOwner(certFile, *config)
		sameOwner(filepath.Join(dir, server.APIKeyFile), *config)
	}
	pin, err := certPin(certFile)
	if err != nil {
		return err
	}

	host := *address
	if host == "" {
		host = serverHost(f)
	}
	if host == "" {
		return fmt.Errorf("%w: the configuration does not say the server's address; give it with -address", errUsage)
	}
	_, port, _ := net.SplitHostPort(f.API.Listen)
	fmt.Fprintln(stdout, PanelLine(host, port, f.API.Token, pin))
	if changed {
		fmt.Fprintf(stderr, "The management API now listens on %s over HTTPS (TCP port %s: open it to the panel).\n%s\n", f.API.Listen, port, restartNote)
		return nil
	}
	// It is told whether the running server answers so, as the panel would
	// reach it.
	c := &apiClient{base: "https://" + net.JoinHostPort("127.0.0.1", port), token: f.API.Token, http: pinnedClient(pin, 5*time.Second)}
	actx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := c.do(actx, http.MethodGet, "/api/status", nil, nil); err != nil {
		fmt.Fprintf(stderr, "The server does not answer so yet (%v). %s\n", err, restartNote)
	}
	return nil
}

const restartNote = "Restart the server for it to take this: systemctl restart novra-server"

// PanelLine is what a panel is given to manage a server: where its API is,
// the token it asks for, and the pin of its certificate's key.
func PanelLine(host, port, token, pin string) string {
	u := url.URL{Scheme: PanelScheme, Host: net.JoinHostPort(host, port), Path: "/"}
	u.RawQuery = url.Values{"token": {token}, "pin": {pin}}.Encode()
	return u.String()
}

// panelListen reads what -listen says: an address, or a port alone.
func panelListen(s string) (string, error) {
	if n, err := strconv.Atoi(s); err == nil {
		s = ":" + strconv.Itoa(n)
	}
	_, port, err := net.SplitHostPort(s)
	if n, perr := strconv.Atoi(port); err != nil || perr != nil || n < 1 || n > 65535 {
		return "", cli.Bad("-listen needs a port or an address with a port, not %q", s)
	}
	return s, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// serverHost is the address clients are told to reach the server by, as
// its ways in say it.
func serverHost(f *server.File) string {
	for _, in := range f.Inbounds {
		if in.Name != "" && in.Type != server.InboundCDN {
			return in.Name
		}
	}
	for _, in := range f.Inbounds {
		if in.Address == "" || in.Type == server.InboundCDN {
			continue
		}
		if host, _, err := net.SplitHostPort(in.Address); err == nil {
			if host != "" {
				return host
			}
		} else {
			return strings.Trim(in.Address, "[]") // an address with no port
		}
	}
	return ""
}

// certPin is the SHA-256 of the public key of the certificate in file, in
// hex: what a panel checks the server by.
func certPin(file string) (string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return "", fmt.Errorf("%s holds no certificate", file)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:]), nil
}

// pinnedClient trusts the one certificate whose key has pin.
func pinnedClient(pin string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, // the pin is checked instead, below
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("no certificate")
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if hex.EncodeToString(sum[:]) != pin {
				return errors.New("the API's certificate is not the one its file names")
			}
			return nil
		},
	}}}
}
