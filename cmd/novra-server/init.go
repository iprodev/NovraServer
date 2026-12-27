// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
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
	xhttpOn := flags.Bool("xhttp", false, "")
	xhttpListen := flags.String("xhttp-listen", "", "")
	xhttpPath := flags.String("xhttp-path", "", "")
	xhttpHost := flags.String("xhttp-host", "", "")
	xhttpMode := flags.String("xhttp-mode", "", "")
	sshOn := flags.Bool("ssh", false, "")
	sshListen := flags.String("ssh-listen", "", "")
	sshUser := flags.String("ssh-user", "", "")
	webrtcOn := flags.Bool("webrtc", false, "")
	webrtcListen := flags.String("webrtc-listen", "", "")
	forms := flags.String("forms", "", "")
	certFile := flags.String("certificate", "", "")
	certKey := flags.String("certificate-key", "", "")
	bare := flags.Bool("bare", false, "")
	flags.Var(&resolvers, "resolver", "")
	if err := parse(flags, args); err != nil {
		return err
	}
	if *bare {
		return initBare(*config, *address, *name, *api, *keyFile, *state, *mode, *upstream, *allowPorts, *allowPrivate, flags, stdout)
	}
	tls := (*name != "" || *address != "") && !*noTLS
	reality := *realityTarget != ""
	if _, _, err := net.SplitHostPort(*realityTarget); reality && err != nil {
		// The real site on its port for HTTPS, if none is given.
		*realityTarget = net.JoinHostPort(*realityTarget, "443")
	}
	quic := *quicOn || *quicPorts != "" || *quicObfs
	xhttp := *xhttpOn || *xhttpListen != "" || *xhttpHost != "" || *xhttpPath != ""
	ssh := *sshOn || *sshListen != "" || *sshUser != ""
	webrtc := *webrtcOn || *webrtcListen != ""
	if *zone == "" && !tls && !reality && *cdnHost == "" && !quic && !xhttp && !ssh && !webrtc {
		return fmt.Errorf("%w: give a way in: -zone for DNS, -name or -address for TLS, -reality-target, -cdn-host, -quic, -xhttp, -ssh or -webrtc", errUsage)
	}
	if (*certFile == "") != (*certKey == "") {
		return fmt.Errorf("%w: -certificate and -certificate-key go together", errUsage)
	}
	if *certFile != "" && *acme {
		return fmt.Errorf("%w: -acme or -certificate, not both", errUsage)
	}
	var formList []string
	if *forms != "" {
		for _, f := range strings.Split(*forms, ",") {
			formList = append(formList, strings.TrimSpace(f))
		}
	}
	// Where reality and QUIC are reached: this machine's address or name.
	host := hostOf(*address)
	if host == "" {
		host = *name
	}
	if (reality || quic || ssh || webrtc || (xhttp && *xhttpHost == "")) && host == "" {
		return fmt.Errorf("%w: reality, QUIC, XHTTP, SSH and WebRTC need -address or -name, where clients reach this machine", errUsage)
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
		Routing: routingFor(*mode),
		Users:   []server.User{},
		State:   *state,
	}
	// A certificate from files, for every way that has one of its own.
	withCert := func(in *server.Inbound) {
		if *certFile != "" {
			in.Certificate, in.CertificateKey = *certFile, *certKey
		}
	}
	if tls {
		in := server.Inbound{Type: server.InboundTLS, Listen: *tlsListen, Name: *name, Address: *address, Decoy: *decoy, Forms: formList}
		if *acme {
			in.Certificate = server.CertACME
		}
		withCert(&in)
		f.Inbounds = append(f.Inbounds, in)
	}
	if xhttp {
		path := *xhttpPath
		if path == "" {
			path = "/" + randomHex(8)
		}
		listen := *xhttpListen
		if listen == "" {
			// Ports Cloudflare passes on: for HTTPS, and for plain HTTP
			// from a CDN.
			listen = ":2053"
			if *xhttpHost != "" {
				listen = ":8080"
			}
		}
		in := server.Inbound{Type: server.InboundXHTTP, Listen: listen, Path: path, Host: *xhttpHost, Mode: *xhttpMode, Forms: formList}
		if *xhttpHost == "" {
			in.Name = *name
			in.Address = net.JoinHostPort(host, portOf(listen, "443"))
			withCert(&in)
		}
		f.Inbounds = append(f.Inbounds, in)
	}
	if ssh {
		listen := *sshListen
		if listen == "" {
			listen = ":2222"
		}
		u := *sshUser
		if u == "" {
			u = "ubuntu"
		}
		f.Inbounds = append(f.Inbounds, server.Inbound{
			Type: server.InboundSSH, Listen: listen, Address: net.JoinHostPort(host, portOf(listen, "22")),
			User: u, Secret: randomHex(16),
		})
	}
	if webrtc {
		listen := *webrtcListen
		if listen == "" {
			listen = ":" + strconv.Itoa(server.WebRTCPort)
		}
		user, secret := server.NewWebRTCCredentials()
		f.Inbounds = append(f.Inbounds, server.Inbound{
			Type: server.InboundWebRTC, Listen: listen, Address: net.JoinHostPort(host, portOf(listen, strconv.Itoa(server.WebRTCPort))),
			User: user, Secret: secret,
		})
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
			Target: *realityTarget, ServerNames: realityNames, Forms: formList,
		})
	}
	if *cdnHost != "" {
		path := *cdnPath
		if path == "" {
			path = "/" + randomHex(8)
		}
		in := server.Inbound{Type: server.InboundCDN, Listen: *cdnListen, Host: *cdnHost, Path: path, Address: *cdnAddress, Forms: formList}
		if *cdnTLS {
			in.Certificate = server.CertSelf
			withCert(&in)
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
		withCert(&in)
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
	if (tls || quic || *cdnTLS || (xhttp && *xhttpHost == "")) && !*acme && *certFile == "" {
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

// initBare writes a configuration with no way in and no user, and the
// management API, through which they are added: by NovraPanel, or by the
// ways and user commands.
func initBare(config, address, name, api, keyFile, state, mode, upstream, allowPorts string, allowPrivate bool, flags interface{ Visit(func(*flag.Flag)) }, stdout io.Writer) error {
	allowed := map[string]bool{"config": true, "address": true, "name": true, "api": true, "key": true, "state": true,
		"mode": true, "upstream": true, "allow-ports": true, "allow-private": true, "bare": true}
	var bad []string
	flags.Visit(func(f *flag.Flag) {
		if !allowed[f.Name] {
			bad = append(bad, "-"+f.Name)
		}
	})
	if len(bad) > 0 {
		return fmt.Errorf("%w: -bare makes a server with no way in and no user, which are added later: not with %s", errUsage, strings.Join(bad, ", "))
	}
	if api == "off" {
		return fmt.Errorf("%w: -bare needs the management API, which the ways are added through", errUsage)
	}
	host := hostOf(address)
	if host == "" {
		host = name
	}
	if host == "" {
		return fmt.Errorf("%w: -bare needs -address (or -name): where clients will reach this machine", errUsage)
	}
	if _, err := os.Stat(config); err == nil {
		return fmt.Errorf("%s is there already: init does not overwrite a configuration", config)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	ports, err := parsePorts(allowPorts)
	if err != nil {
		return err
	}
	f := &server.File{
		Address: host,
		Exit:    server.Exit{Mode: mode, Upstream: upstream, AllowPorts: ports, AllowPrivate: allowPrivate},
		Routing: routingFor(mode),
		Users:   []server.User{},
		API:     &server.API{Listen: api, Token: server.NewToken()},
		State:   state,
	}
	if keyFile != "" {
		f.KeyFile = keyFile
	}
	if err := f.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(config)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	var made string
	if keyFile == "" {
		key := filepath.Join(dir, "server.key")
		switch _, err := os.Stat(key); {
		case err == nil:
		case errors.Is(err, fs.ErrNotExist):
			priv, _, err := server.GenerateKey()
			if err != nil {
				return err
			}
			if err := writeNew(key, []byte(server.FormatKey(priv)+"\n")); err != nil {
				return err
			}
			made = key
		default:
			return err
		}
	} else if _, err := server.ReadKey(keyFile); err != nil {
		return err
	}
	if err := f.WriteFile(config); err != nil {
		if made != "" {
			os.Remove(made)
		}
		return err
	}
	_, err = fmt.Fprintf(stdout, "wrote %s: no way in and no user yet; add them in NovraPanel, or with novra-server ways add and user add\n", config)
	return err
}

// routingFor is the routing a new server begins with: BitTorrent is blocked by a rule.
// A server that passes everything on to another reads nothing and has none.
func routingFor(mode string) *server.Routing {
	if mode == server.ModePipe {
		return nil
	}
	return server.NewRouting()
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
