// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/iprodev/novracore/certs"
	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// certCmd gets certificates from Let's Encrypt, for the server's name or its
// IP address, keeps them beside the configuration (where the running
// server renews them), and lists, renews and forgets them.
func certCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: cert get, files, list, renew or del", errUsage)
	}
	sub, args := args[0], args[1:]
	flags := newFlags("cert " + sub)
	config := flags.String("config", server.DefaultFile, "")
	switch sub {
	case "get":
		email := flags.String("email", "", "")
		challenge := flags.String("challenge", "", "")
		webroot := flags.String("webroot", "", "")
		httpPort := flags.String("http-port", "", "")
		staging := flags.Bool("staging", false, "")
		ca := flags.String("ca", "", "")
		use := flags.String("use", "", "")
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "NAME"); err != nil {
			return err
		}
		name := flags.Arg(0)
		r := certs.Request{Name: name, Email: *email, Challenge: *challenge, Webroot: *webroot, CA: *ca}
		if *staging {
			r.CA = certs.LetsEncryptStaging
		}
		if *httpPort != "" {
			r.HTTPAddr = ":" + strings.TrimPrefix(*httpPort, ":")
		}
		if err := r.Check(); err != nil {
			return fmt.Errorf("%w: %v", errUsage, err)
		}
		if r.Challenge == certs.HTTP && *challenge == "" {
			r.Challenge = chooseChallenge(r)
		}
		dir := filepath.Join(filepath.Dir(*config), server.CertsDir)
		fmt.Fprintf(stderr, "Asking Let's Encrypt for a certificate for %s (proven by %s)...\n", r.Name, challengeName(r))
		gctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		c, err := certs.Obtain(gctx, dir, r, certs.Options{})
		if err != nil {
			return err
		}
		sameOwnerTree(dir, *config)
		fmt.Fprintf(stdout, "certificate: %s\nkey:         %s\nuntil:       %s (the running server renews it)\n", c.CertFile, c.KeyFile, c.NotAfter.Format(time.DateTime))
		if *use != "" {
			return useCertificate(*config, c, *use, stdout)
		}
		return nil
	case "files":
		use := flags.String("use", "", "")
		if err := cli.Parse(flags, namesFirst(args, 2), 2, 2, "CERT KEY"); err != nil {
			return err
		}
		pair, err := tls.LoadX509KeyPair(flags.Arg(0), flags.Arg(1))
		if err != nil {
			return fmt.Errorf("these files are not a certificate and its key: %w", err)
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return err
		}
		if time.Now().After(leaf.NotAfter) {
			return fmt.Errorf("the certificate ended on %s", leaf.NotAfter.Local().Format("2006-01-02"))
		}
		// Copied beside the configuration: the server runs as its own
		// user, who may not read them where they are.
		dir := filepath.Join(filepath.Dir(*config), server.CertsDir, "own")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		c := certs.Certificate{Name: leafName(leaf), CertFile: filepath.Join(dir, "cert.pem"), KeyFile: filepath.Join(dir, "key.pem"), NotAfter: leaf.NotAfter}
		for _, f := range [][2]string{{flags.Arg(0), c.CertFile}, {flags.Arg(1), c.KeyFile}} {
			data, err := os.ReadFile(f[0])
			if err != nil {
				return err
			}
			if err := os.WriteFile(f[1]+".new", data, 0o600); err != nil {
				return err
			}
			if err := os.Rename(f[1]+".new", f[1]); err != nil {
				return err
			}
		}
		sameOwnerTree(filepath.Dir(dir), *config)
		fmt.Fprintf(stdout, "certificate: %s\nkey:         %s\nuntil:       %s (a copy: give the files again when they are renewed)\n", c.CertFile, c.KeyFile, c.NotAfter.Format(time.DateTime))
		if *use != "" {
			return useCertificate(*config, c, *use, stdout)
		}
		return nil
	case "list":
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		list, err := certs.List(filepath.Join(filepath.Dir(*config), server.CertsDir))
		if err != nil {
			return err
		}
		if len(list) == 0 {
			_, err := fmt.Fprintln(stdout, "No certificates from Let's Encrypt: novra-server cert get NAME gets one.")
			return err
		}
		w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tUNTIL\tRENEWED FROM\tFILE")
		for _, c := range list {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", c.Name, when(c.NotAfter), when(c.Renew), c.CertFile)
		}
		return w.Flush()
	case "renew":
		force := flags.Bool("force", false, "")
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		dir := filepath.Join(filepath.Dir(*config), server.CertsDir)
		o := certs.Options{}
		if *force {
			o.Now = func() time.Time { return time.Now().Add(100 * 365 * 24 * time.Hour) }
		}
		renewed, err := certs.RenewDue(ctx, dir, o)
		for _, c := range renewed {
			fmt.Fprintf(stdout, "renewed %s, until %s\n", c.Name, when(c.NotAfter))
		}
		sameOwnerTree(dir, *config)
		if err == nil && len(renewed) == 0 {
			fmt.Fprintln(stdout, "None is due (-force renews them all).")
		}
		return err
	case "del":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "NAME"); err != nil {
			return err
		}
		return certs.Forget(filepath.Join(filepath.Dir(*config), server.CertsDir), flags.Arg(0))
	}
	return cli.Bad("there is no command cert %s", sub)
}

// leafName is the first name or address a certificate is for, other than
// the loopback's.
func leafName(leaf *x509.Certificate) string {
	for _, name := range leaf.DNSNames {
		if name != "localhost" {
			return name
		}
	}
	for _, ip := range leaf.IPAddresses {
		if !ip.IsLoopback() {
			return ip.String()
		}
	}
	return leaf.Subject.CommonName
}

// chooseChallenge is how a name is proven where nothing was said: by HTTP
// on port 80 if it is free, else by TLS on port 443 if that is free.
func chooseChallenge(r certs.Request) string {
	if server.PortFree("tcp", r.HTTPAddr) {
		return certs.HTTP
	}
	if server.PortFree("tcp", r.TLSAddr) {
		return certs.TLS
	}
	return certs.HTTP // and it says the port is taken
}

func challengeName(r certs.Request) string {
	switch r.Challenge {
	case certs.Webroot:
		return "the website's files in " + r.Webroot
	case certs.TLS:
		return "TLS on " + r.TLSAddr
	}
	return "HTTP on " + r.HTTPAddr
}

func when(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// useCertificate puts a certificate's files in the configuration, for the
// ways (and the API) named in what: "all", or some of tls, xhttp, quic,
// cdn, api.
func useCertificate(config string, c certs.Certificate, what string, stdout io.Writer) error {
	f, err := server.ReadFile(config)
	if err != nil {
		return err
	}
	want := strings.Split(what, ",")
	all := slices.Contains(want, "all")
	used, notes := []string{}, []string{}
	for i := range f.Inbounds {
		in := &f.Inbounds[i]
		switch in.Type {
		case server.InboundTLS, server.InboundQUIC:
		case server.InboundXHTTP, server.InboundCDN:
			if in.Host != "" && in.Certificate == "" {
				continue // plain HTTP from the CDN
			}
		default:
			continue
		}
		if all || slices.Contains(want, in.Type) {
			in.Certificate, in.CertificateKey = c.CertFile, c.KeyFile
			if in.Type == server.InboundTLS && in.Name == "" && net.ParseIP(c.Name) == nil {
				in.Name = c.Name
			}
			if in.Type == server.InboundTLS && in.Name != "" && net.ParseIP(c.Name) != nil {
				notes = append(notes, fmt.Sprintf("The tls way sends the name %s, which this certificate for an address is not for: the links pin it. Leave the way's name empty for the apps to check it as a browser does (no name sent).", in.Name))
			}
			used = append(used, in.Type)
		}
	}
	if (all || slices.Contains(want, "api")) && f.API != nil && f.API.TLS {
		f.API.Certificate, f.API.CertificateKey = c.CertFile, c.KeyFile
		used = append(used, "api")
	}
	if len(used) == 0 {
		_, err := fmt.Fprintf(stdout, "No way named in %q takes a certificate; it is kept for later (novra-server cert get NAME -use ...).\n", what)
		return err
	}
	if err := f.WriteFile(config); err != nil {
		return err
	}
	for _, n := range notes {
		fmt.Fprintln(stdout, n)
	}
	_, err = fmt.Fprintf(stdout, "Used for: %s. %s\n", strings.Join(used, ", "), restartNote)
	return err
}

// sameOwnerTree gives what is under dir the owner of the configuration, so
// that the server, which runs as that user, renews it.
func sameOwnerTree(dir, config string) {
	filepath.Walk(dir, func(path string, _ os.FileInfo, err error) error {
		if err == nil {
			sameOwner(path, config)
		}
		return nil
	})
}

// ownMade gives the files the server makes for its ways, the SSH host key
// and the WebRTC certificate, the configuration's owner: where a command
// run as root made them in the file (the server not running), the server
// is to read them.
func ownMade(config string) {
	dir := filepath.Dir(config)
	for _, name := range []string{server.SSHHostKeyFile, server.WebRTCCertificateFile} {
		if p := filepath.Join(dir, name); exists(p) {
			sameOwner(p, config)
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
