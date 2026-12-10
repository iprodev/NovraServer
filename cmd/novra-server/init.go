// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iprodev/novracore/server"
)

// defaultAPI is where init puts the management API.
const defaultAPI = "127.0.0.1:8090"

// initCmd writes a first configuration.
func initCmd(args []string, stdout io.Writer) error {
	flags := newFlags("init")
	var resolvers stringList
	config := flags.String("config", server.DefaultFile, "")
	zone := flags.String("zone", "", "")
	name := flags.String("name", "", "")
	address := flags.String("address", "", "")
	acme := flags.Bool("acme", false, "")
	decoy := flags.String("decoy", "", "")
	user := flags.String("user", "", "")
	keyless := flags.Bool("keyless", false, "")
	keyFile := flags.String("key", "", "")
	api := flags.String("api", defaultAPI, "")
	state := flags.String("state", "", "")
	dnsListen := flags.String("dns-listen", "", "")
	tlsListen := flags.String("tls-listen", "", "")
	mode := flags.String("mode", "", "")
	upstream := flags.String("upstream", "", "")
	allowPorts := flags.String("allow-ports", "", "")
	allowPrivate := flags.Bool("allow-private", false, "")
	qr := flags.Bool("qr", false, "")
	noTLS := flags.Bool("no-tls", false, "")
	realityTarget := flags.String("reality-target", "", "")
	var realityNames stringList
	flags.Var(&realityNames, "reality-name", "")
	realityListen := flags.String("reality-listen", "", "")
	cdnHost := flags.String("cdn-host", "", "")
	cdnPath := flags.String("cdn-path", "", "")
	cdnListen := flags.String("cdn-listen", "", "")
	cdnAddress := flags.String("cdn-address", "", "")
	cdnTLS := flags.Bool("cdn-tls", false, "")
	quicOn := flags.Bool("quic", false, "")
	quicListen := flags.String("quic-listen", "", "")
	quicPorts := flags.String("quic-ports", "", "")
	quicObfs := flags.Bool("quic-obfs", false, "")
	flags.Var(&resolvers, "resolver", "")
	if err := parse(flags, args); err != nil {
		return err
	}
	tls := (*name != "" || *address != "") && !*noTLS
	reality := *realityTarget != ""
	if _, _, err := net.SplitHostPort(*realityTarget); reality && err != nil {
		// The real site on its port for HTTPS, if none is given.
		*realityTarget = net.JoinHostPort(*realityTarget, "443")
	}
	quic := *quicOn || *quicPorts != "" || *quicObfs
	if *zone == "" && !tls && !reality && *cdnHost == "" && !quic {
		return fmt.Errorf("%w: give a way in: -zone for DNS, -name or -address for TLS, -reality-target, -cdn-host or -quic", errUsage)
	}
	// Where reality and QUIC are reached: this machine's address or name.
	host := hostOf(*address)
	if host == "" {
		host = *name
	}
	if (reality || quic) && host == "" {
		return fmt.Errorf("%w: reality and QUIC need -address or -name, where clients reach this machine", errUsage)
	}
	if *acme && *name == "" {
		return fmt.Errorf("%w: -acme needs -name, the server's name that Let's Encrypt is to check", errUsage)
	}
	if _, err := os.Stat(*config); err == nil {
		return fmt.Errorf("%s is there already: init does not overwrite a configuration", *config)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	ports, err := parsePorts(*allowPorts)
	if err != nil {
		return err
	}
	dir := filepath.Dir(*config)

	f := &server.File{
		Keyless: *keyless,
		Exit:    server.Exit{Mode: *mode, Upstream: *upstream, AllowPorts: ports, AllowPrivate: *allowPrivate},
		Users:   []server.User{},
		State:   *state,
	}
	if tls {
		in := server.Inbound{Type: server.InboundTLS, Listen: *tlsListen, Name: *name, Address: *address, Decoy: *decoy}
		if *acme {
			in.Certificate = server.CertACME
		}
		f.Inbounds = append(f.Inbounds, in)
	}
	if reality {
		listen := *realityListen
		if listen == "" {
			// TLS has port 443 where it is on; reality takes it otherwise.
			listen = ":443"
			if tls && portOf(*tlsListen, "443") == "443" {
				listen = ":8443"
			}
		}
		f.Inbounds = append(f.Inbounds, server.Inbound{
			Type: server.InboundReality, Listen: listen, Address: net.JoinHostPort(host, portOf(listen, "443")),
			Target: *realityTarget, ServerNames: realityNames,
		})
	}
	if *cdnHost != "" {
		path := *cdnPath
		if path == "" {
			path = "/" + randomHex(8)
		}
		in := server.Inbound{Type: server.InboundCDN, Listen: *cdnListen, Host: *cdnHost, Path: path, Address: *cdnAddress}
		if *cdnTLS {
			in.Certificate = server.CertSelf
		}
		f.Inbounds = append(f.Inbounds, in)
	}
	if quic {
		in := server.Inbound{Type: server.InboundQUIC, Listen: *quicListen, Name: *name, Ports: *quicPorts}
		if *address != "" {
			in.Address = net.JoinHostPort(host, portOf(*quicListen, "443"))
		}
		if *quicObfs {
			in.Obfs = randomHex(16)
		}
		f.Inbounds = append(f.Inbounds, in)
	}
	if *zone != "" {
		f.Inbounds = append(f.Inbounds, server.Inbound{Type: server.InboundDNS, Listen: *dnsListen, Zone: *zone, Resolvers: resolvers})
	}
	if *api != "off" {
		f.API = &server.API{Listen: *api, Token: server.NewToken()}
	}
	if *user != "" {
		u, err := server.NewUser(*user)
		if err != nil {
			return err
		}
		f.Users = append(f.Users, u)
	}
	if *keyFile != "" {
		f.KeyFile = *keyFile
	}
	// Checked whole before anything is written.
	if err := f.Validate(); err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	var made []string
	undo := func() {
		for _, p := range made {
			os.Remove(p)
		}
	}
	if *keyFile == "" {
		key := filepath.Join(dir, "server.key")
		switch _, err := os.Stat(key); {
		case err == nil:
			// A key made before (by the installer of an older server):
			// kept, and with it the links it signed for.
		case errors.Is(err, fs.ErrNotExist):
			priv, _, err := server.GenerateKey()
			if err != nil {
				return err
			}
			if err := writeNew(key, []byte(server.FormatKey(priv)+"\n")); err != nil {
				return err
			}
			made = append(made, key)
		default:
			return err
		}
	} else if _, err := server.ReadKey(*keyFile); err != nil {
		return err
	}
	if (tls || quic || *cdnTLS) && !*acme {
		cert, key := filepath.Join(dir, server.SelfCertFile), filepath.Join(dir, server.SelfKeyFile)
		if _, err := os.Stat(cert); errors.Is(err, fs.ErrNotExist) {
			certPEM, keyPEM, err := server.MakeSelfCertificate(*name, time.Now())
			if err != nil {
				undo()
				return err
			}
			if err := writeNew(key, keyPEM); err != nil {
				undo()
				return err
			}
			made = append(made, key)
			if err := writeNew(cert, certPEM); err != nil {
				undo()
				return err
			}
			made = append(made, cert)
		}
	}
	if err := f.WriteFile(*config); err != nil {
		undo()
		return err
	}
	fmt.Fprintf(stdout, "wrote %s\n", *config)
	if *user == "" {
		return nil
	}
	s, err := server.Open(*config, nil)
	if err != nil {
		return err
	}
	v, err := s.User(*user)
	if err != nil {
		return err
	}
	return printUser(stdout, v, *qr)
}

// hostOf returns the host of an address that may have a port.
func hostOf(address string) string {
	if h, _, err := net.SplitHostPort(address); err == nil {
		return h
	}
	return strings.Trim(address, "[]")
}

// portOf returns the port of a listening address, or def if it has none.
func portOf(listen, def string) string {
	if _, p, err := net.SplitHostPort(listen); err == nil && p != "" {
		return p
	}
	return def
}

// randomHex returns n random bytes in hexadecimal.
func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// writeNew writes a file that must not be there yet, for its owner alone.
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// apiBase is where a management API listening on listen is reached from
// this machine.
func apiBase(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return ""
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
