// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// routingOf reads the routing of the server whose file is at path, through
// its API where it answers, else from the file; and returns how to put a
// changed one back the same way.
func routingOf(ctx context.Context, path string, note io.Writer) (server.Routing, func(server.Routing) error, error) {
	f, err := server.ReadFile(path)
	if err != nil {
		return server.Routing{}, nil, err
	}
	c, err := runningAPI(ctx, path, f)
	if err != nil {
		return server.Routing{}, nil, err
	}
	if c != nil {
		var r server.Routing
		if err := c.do(ctx, http.MethodGet, "/api/routing", nil, &r); err != nil {
			return server.Routing{}, nil, err
		}
		return r, func(r server.Routing) error { return c.do(ctx, http.MethodPut, "/api/routing", r, nil) }, nil
	}
	var r server.Routing
	if f.Routing != nil {
		r = *f.Routing
	}
	return r, func(r server.Routing) error {
		if r.Torrents == server.TorrentsBlock {
			r.Torrents = "" // so it is by itself
		}
		f.Routing = &r
		if empty(r) {
			f.Routing = nil
		}
		if err := f.Validate(); err != nil {
			return err
		}
		if err := f.WriteFile(path); err != nil {
			return err
		}
		fmt.Fprintln(note, "novra-server: written to the file; if the server is running, reload it to take the change in (systemctl reload novra-server)")
		return nil
	}, nil
}

func empty(r server.Routing) bool {
	return plain(r) && r.Torrents != server.TorrentsAllow
}

// plain reports whether r sends nothing anywhere else than directly.
func plain(r server.Routing) bool {
	return len(r.Rules) == 0 && len(r.Outbounds) == 0 && len(r.Lists) == 0 && (r.Default == "" || r.Default == server.OutboundDirect) && r.DomainStrategy == ""
}

// routingCmd shows and changes the server's routing: where destinations are
// reached from.
func routingCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"show"}, args...)
	}
	sub, args := args[0], args[1:]
	if sub == "outbound" || sub == "rule" {
		if len(args) == 0 {
			return cli.Bad("routing %s needs add or del", sub)
		}
		sub, args = sub+" "+args[0], args[1:]
	}
	flags := newFlags("routing " + sub)
	config := flags.String("config", server.DefaultFile, "")
	change := func(edit func(r *server.Routing) error) error {
		r, put, err := routingOf(ctx, *config, stderr)
		if err != nil {
			return err
		}
		if err := edit(&r); err != nil {
			return err
		}
		if err := r.Validate(); err != nil {
			return err
		}
		return put(r)
	}
	switch sub {
	case "show":
		asJSON := flags.Bool("json", false, "")
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		r, _, err := routingOf(ctx, *config, stderr)
		if err != nil {
			return err
		}
		if *asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(r)
		}
		return printRouting(stdout, r)
	case "outbound add":
		var servers stringList
		kind := flags.String("type", server.OutboundSOCKS5, "")
		flags.Var(&servers, "server", "")
		username := flags.String("username", "", "")
		password := flags.String("password", "", "")
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "TAG"); err != nil {
			return err
		}
		tag := flags.Arg(0)
		if len(servers) == 0 {
			return fmt.Errorf("%w: -server HOST:PORT, once or more", errUsage)
		}
		var list []string
		for _, s := range servers {
			for _, one := range strings.Split(s, ",") {
				if one = strings.TrimSpace(one); one != "" {
					list = append(list, one)
				}
			}
		}
		return change(func(r *server.Routing) error {
			o := server.Outbound{Tag: tag, Type: *kind, Servers: list, Username: *username, Password: *password}
			for i := range r.Outbounds {
				if r.Outbounds[i].Tag == tag {
					r.Outbounds[i] = o
					return nil
				}
			}
			r.Outbounds = append(r.Outbounds, o)
			return nil
		})
	case "outbound del":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "TAG"); err != nil {
			return err
		}
		tag := flags.Arg(0)
		return change(func(r *server.Routing) error {
			for i := range r.Outbounds {
				if r.Outbounds[i].Tag == tag {
					r.Outbounds = append(r.Outbounds[:i], r.Outbounds[i+1:]...)
					// What was sent through it goes nowhere else.
					var kept []server.RoutingRule
					for _, rule := range r.Rules {
						if rule.Outbound != tag {
							kept = append(kept, rule)
						}
					}
					r.Rules = kept
					if r.Default == tag {
						r.Default = ""
					}
					return nil
				}
			}
			return fmt.Errorf("there is no outbound %q", tag)
		})
	case "rule add":
		var domains, suffixes, ips, lists, ports, protocols stringList
		flags.Var(&domains, "domain", "")
		flags.Var(&suffixes, "domain-suffix", "")
		flags.Var(&ips, "ip", "")
		flags.Var(&lists, "list", "")
		flags.Var(&ports, "port", "")
		flags.Var(&protocols, "protocol", "")
		network := flags.String("network", "", "")
		at := flags.Int("at", 0, "")
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "OUTBOUND"); err != nil {
			return err
		}
		split := func(l stringList) []string {
			var out []string
			for _, s := range l {
				out = append(out, entries(s)...)
			}
			return out
		}
		// A list of names, or a name in a form of its own, given as a
		// domain to fit with the names under it, is a domain.
		var suffix []string
		for _, d := range split(suffixes) {
			if strings.ContainsRune(d, ':') {
				domains = append(domains, d)
			} else {
				suffix = append(suffix, d)
			}
		}
		rule := server.RoutingRule{
			Domain: split(domains), DomainSuffix: suffix, IP: split(ips), List: split(lists),
			Port: split(ports), Protocol: split(protocols), Network: *network, Outbound: flags.Arg(0),
		}
		return change(func(r *server.Routing) error {
			if *at < 1 || *at > len(r.Rules) {
				r.Rules = append(r.Rules, rule)
				return nil
			}
			r.Rules = append(r.Rules[:*at-1], append([]server.RoutingRule{rule}, r.Rules[*at-1:]...)...)
			return nil
		})
	case "rule del":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "N"); err != nil {
			return err
		}
		n, err := strconv.Atoi(flags.Arg(0))
		if err != nil {
			return fmt.Errorf("%w: N is the rule's number, as routing show lists them", errUsage)
		}
		return change(func(r *server.Routing) error {
			if n < 1 || n > len(r.Rules) {
				return fmt.Errorf("there is no rule %d", n)
			}
			r.Rules = append(r.Rules[:n-1], r.Rules[n:]...)
			return nil
		})
	case "torrents":
		if err := cli.Parse(flags, namesFirst(args, 1), 0, 1, "block|allow"); err != nil {
			return err
		}
		switch flags.Arg(0) {
		case "":
			r, _, err := routingOf(ctx, *config, stderr)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, torrents(r))
			return err
		case server.TorrentsBlock, server.TorrentsAllow:
			return change(func(r *server.Routing) error {
				r.Torrents = flags.Arg(0)
				return nil
			})
		}
		return fmt.Errorf("%w: block or allow", errUsage)
	case "default":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "OUTBOUND"); err != nil {
			return err
		}
		return change(func(r *server.Routing) error {
			r.Default = flags.Arg(0)
			return nil
		})
	case "set":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "FILE"); err != nil {
			return err
		}
		var data []byte
		var err error
		if flags.Arg(0) == "-" {
			data, err = allFrom(ctx, io.LimitReader(os.Stdin, 1<<20))
		} else {
			data, err = os.ReadFile(flags.Arg(0))
		}
		if err != nil {
			return err
		}
		var next server.Routing
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&next); err != nil {
			return fmt.Errorf("the routing: %w", err)
		}
		return change(func(r *server.Routing) error {
			*r = next
			return nil
		})
	case "clear":
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		return change(func(r *server.Routing) error {
			*r = server.Routing{}
			return nil
		})
	}
	return cli.Bad("there is no command routing %s (want show, outbound add|del, rule add|del, torrents, default, set or clear)", sub)
}

// entries reads what an option of a rule names, several with commas. A regular
// expression may hold commas itself: it goes to the end.
func entries(s string) []string {
	var out []string
	for s != "" {
		one, rest, _ := strings.Cut(s, ",")
		if t := strings.TrimSpace(s); strings.HasPrefix(t, "regexp:") {
			one, rest = t, ""
		}
		if one = strings.TrimSpace(one); one != "" {
			out = append(out, one)
		}
		s = rest
	}
	return out
}

// torrents says what becomes of BitTorrent.
func torrents(r server.Routing) string {
	switch {
	case r.BlocksTorrents():
		return "Torrents: blocked"
	case r.Torrents == server.TorrentsAllow:
		return "Torrents: allowed"
	}
	return "Torrents: by the rules for the protocol bittorrent"
}

// printRouting shows a routing as people read it.
func printRouting(w io.Writer, r server.Routing) error {
	if plain(r) {
		_, err := fmt.Fprintf(w, "No routing: every destination is reached from this server directly.\n%s\n", torrents(r))
		return err
	}
	if len(r.Outbounds) > 0 {
		fmt.Fprintln(w, "Outbounds:")
		for _, o := range r.Outbounds {
			who := ""
			if o.Username != "" {
				who = " (as " + o.Username + ")"
			}
			fmt.Fprintf(w, "  %s: %s %s%s\n", o.Tag, o.Type, strings.Join(o.Servers, ", "), who)
		}
	}
	if len(r.Rules) > 0 {
		fmt.Fprintln(w, "Rules, the first that fits decides:")
		for i, rule := range r.Rules {
			fmt.Fprintf(w, "  %d. %s -> %s\n", i+1, describeRule(rule), rule.Outbound)
		}
	}
	def := r.Default
	if def == "" {
		def = server.OutboundDirect
	}
	_, err := fmt.Fprintf(w, "Everything else -> %s\n%s\n", def, torrents(r))
	return err
}

func describeRule(r server.RoutingRule) string {
	var parts []string
	add := func(what string, list []string) {
		if len(list) > 0 {
			parts = append(parts, what+" "+strings.Join(list, ","))
		}
	}
	add("domain", r.Domain)
	add("domain-suffix", r.DomainSuffix)
	add("ip", r.IP)
	add("list", r.List)
	add("port", r.Port)
	add("protocol", r.Protocol)
	if r.Network != "" {
		parts = append(parts, "network "+r.Network)
	}
	if len(parts) == 0 {
		return "everything"
	}
	return strings.Join(parts, "; ")
}
