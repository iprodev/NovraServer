// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// linksNote is said when a change makes the links given out before wrong.
const linksNote = "The links people have hold the old way: give them theirs again (novra-server user show NAME -qr), after the restart."

// waysCmd lists the server's ways in, and changes them: their ports, on and
// off, and new ones.
func waysCmd(args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"list"}, args...)
	}
	sub, args := args[0], args[1:]
	flags := newFlags("ways " + sub)
	config := flags.String("config", server.DefaultFile, "")
	switch sub {
	case "list":
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		f, err := server.ReadFile(*config)
		if err != nil {
			return err
		}
		return printWays(stdout, f)
	case "port":
		if err := cli.Parse(flags, namesFirst(args, 2), 2, 2, "N PORT"); err != nil {
			return err
		}
		return changeWay(*config, flags.Arg(0), stdout, func(f *server.File, in *server.Inbound) error {
			port, err := strconv.Atoi(flags.Arg(1))
			if err != nil || port < 1 || port > 65535 {
				return fmt.Errorf("%w: %q is not a port", errUsage, flags.Arg(1))
			}
			return movePort(f, in, port)
		})
	case "off", "on":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "N"); err != nil {
			return err
		}
		return changeWay(*config, flags.Arg(0), stdout, func(_ *server.File, in *server.Inbound) error {
			in.Disabled = sub == "off"
			return nil
		})
	case "del":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "N"); err != nil {
			return err
		}
		f, err := server.ReadFile(*config)
		if err != nil {
			return err
		}
		i, err := wayIndex(f, flags.Arg(0))
		if err != nil {
			return err
		}
		f.Inbounds = append(f.Inbounds[:i], f.Inbounds[i+1:]...)
		if err := f.Validate(); err != nil {
			return err
		}
		if err := f.WriteFile(*config); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "Removed. %s\n%s\n", restartNote, linksNote)
		return err
	case "add":
		port := flags.Int("port", 0, "")
		target := flags.String("target", "", "")
		user := flags.String("ssh-user", "", "")
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "TYPE"); err != nil {
			return err
		}
		f, err := server.ReadFile(*config)
		if err != nil {
			return err
		}
		in, err := newWay(f, flags.Arg(0), *port, *target, *user)
		if err != nil {
			return err
		}
		f.Inbounds = append(f.Inbounds, in)
		if err := f.Validate(); err != nil {
			return err
		}
		if err := f.WriteFile(*config); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "Added %s on %s. Open the port, and restart: systemctl restart novra-server\n%s\n", in.Type, strings.Join(in.Sockets(), ", "), linksNote)
		return err
	}
	return cli.Bad("there is no command ways %s (want list, port, on, off, add or del)", sub)
}

// printWays lists the ways in, numbered as the commands take them.
func printWays(w io.Writer, f *server.File) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "N\tWAY\tLISTENS ON\tCLIENTS REACH\t")
	for i, in := range f.Inbounds {
		reach := in.Address
		switch {
		case in.Host != "":
			reach = in.Host + " (through the CDN)"
		case reach == "" && in.Name != "":
			reach = in.Name
		case in.Type == server.InboundDNS:
			reach = in.Zone
		}
		more := ""
		if in.Disabled {
			more = "off"
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", i+1, in.Type, strings.Join(in.Sockets(), ", "), reach, more)
	}
	return tw.Flush()
}

// wayIndex finds a way by its number, or by its type where it is the only
// one of it.
func wayIndex(f *server.File, which string) (int, error) {
	if n, err := strconv.Atoi(which); err == nil {
		if n < 1 || n > len(f.Inbounds) {
			return 0, fmt.Errorf("there is no way %d (novra-server ways lists them)", n)
		}
		return n - 1, nil
	}
	found := -1
	for i, in := range f.Inbounds {
		if in.Type == which {
			if found >= 0 {
				return 0, fmt.Errorf("there are several %s ways: give its number (novra-server ways lists them)", which)
			}
			found = i
		}
	}
	if found < 0 {
		return 0, fmt.Errorf("there is no %s way", which)
	}
	return found, nil
}

func changeWay(config, which string, stdout io.Writer, edit func(f *server.File, in *server.Inbound) error) error {
	f, err := server.ReadFile(config)
	if err != nil {
		return err
	}
	i, err := wayIndex(f, which)
	if err != nil {
		return err
	}
	if err := edit(f, &f.Inbounds[i]); err != nil {
		return err
	}
	if err := f.Validate(); err != nil {
		return err
	}
	if err := f.WriteFile(config); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "Changed: %s on %s. %s\n%s\n", f.Inbounds[i].Type, strings.Join(f.Inbounds[i].Sockets(), ", "), restartNote, linksNote)
	return err
}

// movePort has a way listen on port, and the links say so, where they said
// the old one; it refuses a port something else has.
func movePort(f *server.File, in *server.Inbound, port int) error {
	host, old, err := net.SplitHostPort(in.ListenAddress())
	if err != nil {
		return err
	}
	if strconv.Itoa(port) == old {
		return nil
	}
	network := "tcp"
	if in.Type == server.InboundQUIC {
		network = "udp"
	}
	if !portFree(network, net.JoinHostPort(host, strconv.Itoa(port))) {
		return fmt.Errorf("%s port %d is taken on this machine", strings.ToUpper(network), port)
	}
	if in.Type == server.InboundDNS {
		return errors.New("the DNS way answers on port 53, where resolvers ask")
	}
	in.Listen = net.JoinHostPort(host, strconv.Itoa(port))
	if in.Address != "" && in.Host == "" {
		if h, p, err := net.SplitHostPort(in.Address); err == nil && p == old {
			in.Address = net.JoinHostPort(h, strconv.Itoa(port))
		}
	}
	return nil
}

// freePort is the first of the ports that is free on this machine, or one at
// random above 20000.
func freePort(network string, ports ...int) int {
	for _, p := range ports {
		if p > 0 && portFree(network, ":"+strconv.Itoa(p)) {
			return p
		}
	}
	for range 200 {
		p := 20000 + rand.IntN(40000)
		if portFree(network, ":"+strconv.Itoa(p)) {
			return p
		}
	}
	return 0
}

// newWay is a way in of the type asked for, on a free port, reached where
// the server's other ways are.
func newWay(f *server.File, kind string, port int, target, sshUser string) (server.Inbound, error) {
	host := serverHost(f)
	name := ""
	for _, in := range f.Inbounds {
		if in.Name != "" && in.Type != server.InboundCDN {
			name = in.Name
		}
	}
	if host == "" {
		return server.Inbound{}, errors.New("the configuration does not say where clients reach this machine")
	}
	pick := func(network string, prefer ...int) (string, error) {
		if port != 0 {
			if !portFree(network, ":"+strconv.Itoa(port)) {
				return "", fmt.Errorf("%s port %d is taken on this machine", strings.ToUpper(network), port)
			}
			return strconv.Itoa(port), nil
		}
		p := freePort(network, prefer...)
		if p == 0 {
			return "", errors.New("no free port was found")
		}
		return strconv.Itoa(p), nil
	}
	switch kind {
	case server.InboundTLS:
		p, err := pick("tcp", 443, 8443, 2096, 2087)
		if err != nil {
			return server.Inbound{}, err
		}
		return server.Inbound{Type: kind, Listen: ":" + p, Name: name, Address: net.JoinHostPort(host, p)}, nil
	case server.InboundXHTTP:
		p, err := pick("tcp", 2053, 2083, 8443, 2096)
		if err != nil {
			return server.Inbound{}, err
		}
		return server.Inbound{Type: kind, Listen: ":" + p, Name: name, Address: net.JoinHostPort(host, p), Path: "/" + randomHex(8)}, nil
	case server.InboundSSH:
		p, err := pick("tcp", 2222, 22222, 2022)
		if err != nil {
			return server.Inbound{}, err
		}
		if sshUser == "" {
			sshUser = "ubuntu"
		}
		return server.Inbound{Type: kind, Listen: ":" + p, Address: net.JoinHostPort(host, p), User: sshUser, Secret: randomHex(16)}, nil
	case server.InboundQUIC:
		p, err := pick("udp", 443, 8443, 2053)
		if err != nil {
			return server.Inbound{}, err
		}
		return server.Inbound{Type: kind, Listen: ":" + p, Name: name, Address: net.JoinHostPort(host, p)}, nil
	case server.InboundReality:
		if target == "" {
			return server.Inbound{}, fmt.Errorf("%w: reality needs -target, the real site (www.example.org)", errUsage)
		}
		if _, _, err := net.SplitHostPort(target); err != nil {
			target = net.JoinHostPort(target, "443")
		}
		p, err := pick("tcp", 443, 8443, 2087)
		if err != nil {
			return server.Inbound{}, err
		}
		return server.Inbound{Type: kind, Listen: ":" + p, Address: net.JoinHostPort(host, p), Target: target}, nil
	}
	return server.Inbound{}, fmt.Errorf("%w: a way to add is tls, xhttp, ssh, quic or reality", errUsage)
}
