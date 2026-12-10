// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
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
	flags.Var(&resolvers, "resolver", "")
	if err := parse(flags, args); err != nil {
		return err
	}
	if *zone == "" && *name == "" && *address == "" {
		return fmt.Errorf("%w: give -zone for a way in over DNS, -name or -address for one over TLS, or both", errUsage)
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
	if *name != "" || *address != "" {
		in := server.Inbound{Type: server.InboundTLS, Listen: *tlsListen, Name: *name, Address: *address, Decoy: *decoy}
		if *acme {
			in.Certificate = server.CertACME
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
	if (*name != "" || *address != "") && !*acme {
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
