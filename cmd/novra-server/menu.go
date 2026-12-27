// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// installURL is where the installer of the latest release is.
const installURL = "https://github.com/iprodev/NovraServer/releases/latest/download/install.sh"

// shortInstall is the installer as people fetch it, newest first.
const shortInstall = "https://raw.githubusercontent.com/iprodev/NovraServer/main/install.sh"

// menu is the server's menu: what the commands do, asked for by number, as
// people who manage a server from a phone's terminal like it.
type menu struct {
	ctx            context.Context
	in             *bufio.Reader
	out, errOut    io.Writer
	config         string
	svc            *manager // nil where neither systemd nor OpenRC runs
	done           bool
	runCommandLine func(name string, args ...string) error
}

// menuCmd opens the menu.
func menuCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := newFlags("menu")
	config := flags.String("config", server.DefaultFile, "")
	if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
		return err
	}
	if _, err := os.Stat(*config); err != nil {
		return fmt.Errorf("%s: %w (install the server first: bash <(curl -Ls %s))", *config, err, shortInstall)
	}
	m := &menu{ctx: ctx, in: bufio.NewReader(stdin), out: stdout, errOut: stderr, config: *config,
		runCommandLine: func(name string, args ...string) error {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
			return cmd.Run()
		}}
	if svc := systemManager(stdout, stderr); !svc.none {
		svc.run = m.runCommandLine
		m.svc = &svc
	}
	return m.run()
}

// ask asks a question; def is the answer if none is given. At the end of
// the input, or at Ctrl+C, the menu closes.
func (m *menu) ask(question, def string) string {
	if def != "" {
		fmt.Fprintf(m.out, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(m.out, "%s: ", question)
	}
	line, err := lineFrom(m.ctx, m.in)
	if err != nil && line == "" {
		m.done = true
		fmt.Fprintln(m.out)
		return ""
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func (m *menu) yes(question string) bool {
	a := strings.ToLower(m.ask(question+" (y/n)", "n"))
	return a == "y" || a == "yes"
}

// do runs one of the program's commands, and says what went wrong.
func (m *menu) do(args ...string) {
	args = append(args, "-config", m.config)
	if err := dispatch(m.ctx, args, m.out, m.errOut); err != nil {
		fmt.Fprintln(m.errOut, "novra-server:", strings.TrimPrefix(err.Error(), cli.ErrUsage.Error()+": "))
	}
}

// choose shows the items and reads which one is wanted.
func (m *menu) choose(title string, items []string) string {
	fmt.Fprintf(m.out, "\n%s\n", title)
	for i, item := range items {
		fmt.Fprintf(m.out, "  %2d. %s\n", i+1, item)
	}
	fmt.Fprintf(m.out, "   0. %s\n", "Back")
	return m.ask("Choose", "")
}

func (m *menu) run() error {
	for !m.done {
		fmt.Fprintf(m.out, "\n%s\n", about())
		if m.svc != nil {
			state := "stopped"
			if m.svc.active() {
				state = "running"
			}
			fmt.Fprintf(m.out, "The service: %s\n", state)
		}
		fmt.Fprintln(m.out, `
  1. Users
  2. Ways in, and their ports
  3. Routing: sites and addresses through a proxy (LightWarp)
  4. Certificates: Let's Encrypt, or your own files
  5. NovraPanel: let it manage this server
  6. The service: start, stop, restart, its log, update, uninstall
  0. Leave`)
		switch m.ask("Choose", "") {
		case "1":
			m.users()
		case "2":
			m.ways()
		case "3":
			m.routing()
		case "4":
			m.certificates()
		case "5":
			m.panel()
		case "6":
			m.service()
		case "0", "q", "exit":
			return nil
		case "":
		default:
			fmt.Fprintln(m.out, "Give a number from the list.")
		}
	}
	return nil
}

func (m *menu) users() {
	for !m.done {
		switch m.choose("Users", []string{"List them, with what they used", "Add one", "Show one's link and QR code", "Change one (quota, days, on or off, a new key)", "Delete one"}) {
		case "1":
			m.do("user", "list")
		case "2":
			name := m.ask("The new user's name", "")
			if name == "" {
				continue
			}
			args := []string{"user", "add", name, "-qr"}
			if q := m.ask("Quota (50GB, 1TB; none for no limit)", ""); q != "" {
				args = append(args, "-quota", q)
			}
			if d := m.ask("Days it lasts (none for no end)", ""); d != "" {
				args = append(args, "-days", d)
			}
			if n := m.ask("Devices at once (none for any number)", ""); n != "" {
				args = append(args, "-devices", n)
			}
			m.do(args...)
		case "3":
			if name := m.ask("Whose link", ""); name != "" {
				m.do("user", "show", name, "-qr")
			}
		case "4":
			name := m.ask("Which user", "")
			if name == "" {
				continue
			}
			args := []string{"user", "set", name}
			if q := m.ask("New quota (none to keep it)", ""); q != "" {
				args = append(args, "-quota", q)
			}
			if d := m.ask("Days from now (none to keep them)", ""); d != "" {
				args = append(args, "-days", d)
			}
			if n := m.ask("Devices at once (none to keep it, 0 for any number)", ""); n != "" {
				args = append(args, "-devices", n)
			}
			switch strings.ToLower(m.ask("On or off (none to keep it)", "")) {
			case "on":
				args = append(args, "-on")
			case "off":
				args = append(args, "-off")
			}
			if m.yes("Start what they used again from zero?") {
				args = append(args, "-reset")
			}
			if m.yes("A new key, so that the old link stops working?") {
				args = append(args, "-new-key")
			}
			m.do(args...)
		case "5":
			if name := m.ask("Whom to delete", ""); name != "" && m.yes("Delete "+name+"? Their link stops working") {
				m.do("user", "del", name)
			}
		case "0", "":
			return
		}
	}
}

func (m *menu) ways() {
	for !m.done {
		switch m.choose("Ways in", []string{"List them, with their ports", "Change a way's port", "Add a way (tls, reality, xhttp, quic, webrtc, ssh, scrambled, cdn, dns, turn)", "Turn a way off or on", "Remove a way", "Where clients reach this server (a domain, or an address)"}) {
		case "1":
			m.do("ways", "list")
		case "2":
			m.do("ways", "list")
			n := m.ask("Which way (its number)", "")
			port := m.ask("The new port", "")
			if n != "" && port != "" {
				m.do("ways", "port", n, port)
				m.offerReload()
			}
		case "3":
			kind := m.ask("Which (tls, reality, xhttp, quic, webrtc, ssh, scrambled, cdn, dns, turn)", "xhttp")
			args := []string{"ways", "add", kind}
			switch kind {
			case server.InboundReality:
				args = append(args, "-target", m.ask("The real site it looks like", "www.microsoft.com"))
			case server.InboundCDN:
				args = append(args, "-host", m.ask("The name at Cloudflare, proxied, pointing here (cdn.example.com)", ""))
			case server.InboundDNS:
				args = append(args, "-zone", m.ask("The zone the server answers DNS for (t.example.com)", ""))
			case server.InboundXHTTP:
				if strings.HasPrefix(strings.ToLower(m.ask("Without TLS, as plain web requests (y/N)", "n")), "y") {
					args = append(args, "-plain")
				} else if strings.HasPrefix(strings.ToLower(m.ask("Over HTTP/3 as well, QUIC on the same port over UDP (y/N)", "n")), "y") {
					args = append(args, "-http3")
				}
			}
			if kind != server.InboundDNS {
				if p := m.ask("Its port (none: one that is free)", ""); p != "" {
					args = append(args, "-port", p)
				}
			}
			m.do(args...)
			m.offerReload()
		case "4":
			m.do("ways", "list")
			n := m.ask("Which way (its number)", "")
			if n == "" {
				continue
			}
			if strings.ToLower(m.ask("On or off", "off")) == "on" {
				m.do("ways", "on", n)
			} else {
				m.do("ways", "off", n)
			}
			m.offerReload()
		case "5":
			m.do("ways", "list")
			if n := m.ask("Which way to remove (its number)", ""); n != "" && m.yes("Remove way "+n+"?") {
				m.do("ways", "del", n)
				m.offerReload()
			}
		case "6":
			m.do("ways", "address")
			if host := m.ask("The domain or address (a domain can point to a new address later, and to IPv6 too)", ""); host != "" {
				args := []string{"ways", "address", host}
				if m.yes("Every way reached there too?") {
					args = append(args, "-ways")
				}
				m.do(args...)
				m.offerReload()
			}
		case "0", "":
			return
		}
	}
}

func (m *menu) routing() {
	for !m.done {
		switch m.choose("Routing", []string{
			"Show it",
			"Add a proxy (SOCKS5 or HTTP, such as LightWarp's)",
			"Send sites or addresses through a proxy, or block them (a rule)",
			"Remove a rule",
			"Remove a proxy",
			"Where everything else goes (direct, block, or a proxy)",
			"Add a balancer: it chooses among proxies for each connection",
			"Remove a balancer",
			"See how the proxies do, and which a balancer takes now",
			"Remove all routing, but for the rules that block torrents and local addresses",
		}) {
		case "1":
			m.do("routing", "show")
		case "2":
			tag := m.ask("Its name (letters, digits, - and _)", "lightwarp")
			kind := m.ask("socks5 or http", "socks5")
			servers := m.ask("Its address, host:port; several with commas, used in turn", "127.0.0.1:1080")
			args := []string{"routing", "outbound", "add", tag, "-type", kind, "-server", servers}
			if u := m.ask("Its username (none if it asks for none)", ""); u != "" {
				args = append(args, "-username", u, "-password", m.ask("Its password", ""))
			}
			m.do(args...)
		case "3":
			out := m.ask("Where they go: the name of a proxy or a balancer, direct or block", "lightwarp")
			args := []string{"routing", "rule", "add", out}
			fmt.Fprintln(m.out, "What it fits; leave out what you do not need. Several with commas.")
			if v := m.ask("Domains and the names under them (openai.com, geosite:google)", ""); v != "" {
				args = append(args, "-domain-suffix", v)
			}
			if v := m.ask("Addresses (1.2.3.4, 10.0.0.0/8, geoip:ir)", ""); v != "" {
				args = append(args, "-ip", v)
			}
			if v := m.ask("Lists (ir, private)", ""); v != "" {
				args = append(args, "-list", v)
			}
			if v := m.ask("Ports (443, 8000-8100)", ""); v != "" {
				args = append(args, "-port", v)
			}
			if v := m.ask("Network (tcp or udp; none for both)", ""); v != "" {
				args = append(args, "-network", v)
			}
			if v := m.ask("Protocols (tls, http, quic, bittorrent)", ""); v != "" {
				args = append(args, "-protocol", v)
			}
			if v := m.ask("Users (their names; none for all)", ""); v != "" {
				args = append(args, "-user", v)
			}
			m.do(args...)
		case "4":
			m.do("routing", "show")
			if n := m.ask("Which rule (its number)", ""); n != "" {
				m.do("routing", "rule", "del", n)
			}
		case "5":
			m.do("routing", "show")
			if tag := m.ask("Which proxy (its name); its rules go too", ""); tag != "" {
				m.do("routing", "outbound", "del", tag)
			}
		case "6":
			m.do("routing", "default", m.ask("direct, block, or the name of a proxy or a balancer", server.OutboundDirect))
		case "7":
			tag := m.ask("Its name (letters, digits, - and _)", "balancer")
			args := []string{"routing", "balancer", "add", tag, "-selector", m.ask("The proxies it chooses among: their names, or how they begin; several with commas", "")}
			how := m.ask("How: random, round_robin, least_ping (answers soonest) or least_load (steadiest)", server.StrategyRandom)
			if v := m.ask("Where a connection goes when none of them answers (a proxy's name, direct or block; none for where everything else goes)", ""); v != "" {
				args = append(args, "-fallback-tag", v)
			}
			if how == server.StrategyLeastPing || how == server.StrategyLeastLoad {
				fmt.Fprintln(m.out, "The server tries the proxies all the time, to know how they do.")
				m.do("routing", "observatory", "set", "-subject-selector", args[5])
			}
			m.do(append(args, "-strategy", how)...)
		case "8":
			m.do("routing", "show")
			if tag := m.ask("Which balancer (its name); its rules go too", ""); tag != "" {
				m.do("routing", "balancer", "del", tag)
			}
		case "9":
			m.do("routing", "observatory")
		case "10":
			if m.yes("Remove every proxy, and every rule but that one?") {
				m.do("routing", "clear")
			}
		case "0", "":
			return
		}
	}
}

func (m *menu) certificates() {
	for !m.done {
		choice := m.choose("Certificates (Let's Encrypt checks this machine on TCP port 80 or 443, open to the world)", []string{
			"Let's Encrypt, for a domain name (it must point to this machine)",
			"Let's Encrypt, for this machine's IP address (about six days; renewed by the server)",
			"Your own certificate files",
			"List those from Let's Encrypt",
			"Renew them now",
		})
		switch choice {
		case "1", "2":
			if m.done {
				return
			}
			f, err := server.ReadFile(m.config)
			if err != nil {
				fmt.Fprintln(m.errOut, "novra-server:", err)
				continue
			}
			question, def := "The domain name", ""
			if choice == "2" {
				question, def = "This machine's IP address, as the world reaches it", f.Host()
			}
			name := m.ask(question, def)
			if name == "" {
				continue
			}
			args := []string{"cert", "get", name}
			switch m.ask("Proven by: 1. HTTP on port 80 (it must be free)  2. TLS on port 443 (free)  3. a website on port 80 (its directory)", "1") {
			case "2":
				args = append(args, "-challenge", "tls")
			case "3":
				args = append(args, "-challenge", "webroot", "-webroot", m.ask("The website's directory", "/var/www/html"))
			default:
				args = append(args, "-challenge", "http")
			}
			if e := m.ask("An email for Let's Encrypt's notices (none is fine)", ""); e != "" {
				args = append(args, "-email", e)
			}
			if m.yes("Use it for the ways in over TLS and for the API?") {
				args = append(args, "-use", "all")
			}
			m.do(args...)
			m.offerRestart()
		case "3":
			cert := m.ask("The certificate's file, with its chain (PEM)", "")
			if cert == "" {
				continue
			}
			key := m.ask("Its key's file", "")
			if key == "" {
				continue
			}
			args := []string{"cert", "files", cert, key}
			if m.yes("Use it for the ways in over TLS and for the API?") {
				args = append(args, "-use", "all")
			}
			m.do(args...)
			m.offerRestart()
		case "4":
			m.do("cert", "list")
		case "5":
			m.do("cert", "renew", "-force")
		case "0", "":
			return
		}
	}
}

func (m *menu) panel() {
	for !m.done {
		switch m.choose("NovraPanel", []string{"Let it manage this server: the API on a port, and the line to paste into the panel", "Show the line again", "Stop it: the API back on the loopback, with a new token"}) {
		case "1":
			port := m.ask("The API's port", fmt.Sprint(server.FreePort("tcp", 8090, 8091, 9090)))
			m.do("panel", "-listen", port)
			m.offerRestart()
		case "2":
			m.do("panel")
		case "3":
			if m.yes("Stop the panel managing this server?") {
				m.do("panel", "-off")
				m.offerRestart()
			}
		case "0", "":
			return
		}
	}
}

func (m *menu) service() {
	for !m.done {
		switch m.choose("The service", []string{
			"Start it", "Stop it", "Restart it", "Its status", "Its last log lines",
			"Start it with the machine", "Do not start it with the machine",
			"Update to the latest release (users and settings stay)",
			"Uninstall",
			"UDP datagrams that are too large for the line: sent in fragments, or not at all",
		}) {
		case "1":
			m.svcDo("start")
		case "2":
			if m.yes("Stop the server? Its users cannot connect until it is started") {
				m.svcDo("stop")
			}
		case "3":
			m.restart()
		case "4":
			m.svcDo("status")
		case "5":
			if m.svc == nil {
				fmt.Fprintln(m.errOut, "novra-server: this machine runs neither systemd nor OpenRC")
				continue
			}
			if err := m.svc.log(50, false); err != nil {
				fmt.Fprintln(m.errOut, "novra-server:", err)
			}
		case "6":
			m.svcDo("enable")
		case "7":
			m.svcDo("disable")
		case "8":
			if err := updateCmd(m.ctx, nil, m.out, m.errOut); err != nil {
				fmt.Fprintln(m.errOut, "novra-server:", err)
			}
		case "9":
			purge := m.ask("Remove: 1. the server; its key, settings and users stay  2. the server with everything", "1")
			if purge != "1" && purge != "2" {
				continue
			}
			if m.yes("Uninstall novra-server?") {
				args := []string{"-yes"}
				if purge == "2" {
					args = append(args, "-purge")
				}
				if err := uninstallCmd(m.ctx, args, nil, m.out, m.errOut); err != nil {
					fmt.Fprintln(m.errOut, "novra-server:", err)
					continue
				}
				m.done = true
			}
		case "10":
			m.do("udp-fragmentation")
			if v := m.ask("allow or never (nothing leaves it as it is)", ""); v != "" {
				m.do("udp-fragmentation", v)
			}
		case "0", "":
			return
		}
	}
}

// svcDo does something to the server's service, and says what went wrong.
func (m *menu) svcDo(action string) {
	if m.svc == nil {
		fmt.Fprintln(m.errOut, "novra-server: this machine runs neither systemd nor OpenRC")
		return
	}
	if err := m.svc.do(action); err != nil {
		fmt.Fprintln(m.errOut, "novra-server:", err)
	}
}

// offerRestart asks to restart the server, for it to take a change in.
// offerReload offers to have the server read its file again, where a
// change to its ways was made there: through its API they change at once.
func (m *menu) offerReload() {
	f, err := server.ReadFile(m.config)
	if err != nil {
		return
	}
	if c, _ := runningAPI(m.ctx, m.config, f); c != nil {
		return
	}
	if m.svc != nil && m.yes("Have the server read its file again now?") {
		m.svcDo("reload")
	}
}

func (m *menu) offerRestart() {
	if m.svc != nil && m.yes("Restart the server now?") {
		m.restart()
	}
}

func (m *menu) restart() {
	m.svcDo("restart")
}
