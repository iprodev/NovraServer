// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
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
		f.Routing = &r
		if r.Plain() {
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

// routingCmd shows and changes the server's routing: where destinations are
// reached from.
func routingCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"show"}, args...)
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "outbound", "rule", "balancer":
		if len(args) == 0 {
			return cli.Bad("routing %s needs add or del", sub)
		}
		sub, args = sub+" "+args[0], args[1:]
	case "observatory":
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			args = append([]string{"show"}, args...)
		}
		sub, args = sub+" "+args[0], args[1:]
	}
	flags := newFlags("routing " + sub)
	config := flags.String("config", server.DefaultFile, "")
	// split takes several with commas, of an option given once or more.
	split := func(l stringList) []string {
		var out []string
		for _, s := range l {
			out = append(out, entries(s)...)
		}
		return out
	}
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
		return change(func(r *server.Routing) error {
			o := server.Outbound{Tag: tag, Type: *kind, Servers: split(servers), Username: *username, Password: *password}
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
					forget(r, tag)
					return nil
				}
			}
			return fmt.Errorf("there is no outbound %q", tag)
		})
	case "balancer add":
		var selector, baselines stringList
		flags.Var(&selector, "selector", "")
		strategy := flags.String("strategy", "", "")
		fallback := flags.String("fallback-tag", "", "")
		expected := flags.Int("expected", 0, "")
		maxRTT := flags.String("max-rtt", "", "")
		tolerance := flags.Float64("tolerance", 0, "")
		flags.Var(&baselines, "baseline", "")
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "TAG"); err != nil {
			return err
		}
		if len(selector) == 0 {
			return fmt.Errorf("%w: -selector TAG[,TAG...], the proxies it chooses among, or how their tags begin", errUsage)
		}
		b := server.Balancer{Tag: flags.Arg(0), Selector: split(selector), FallbackTag: *fallback, Strategy: server.Strategy{Type: *strategy}}
		if *expected != 0 || *maxRTT != "" || *tolerance != 0 || len(baselines) > 0 {
			b.Strategy.Settings = &server.LeastLoad{Expected: *expected, MaxRTT: *maxRTT, Tolerance: *tolerance, Baselines: split(baselines)}
		}
		return change(func(r *server.Routing) error {
			for i := range r.Balancers {
				if r.Balancers[i].Tag == b.Tag {
					r.Balancers[i] = b
					return nil
				}
			}
			r.Balancers = append(r.Balancers, b)
			return nil
		})
	case "balancer del":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "TAG"); err != nil {
			return err
		}
		tag := flags.Arg(0)
		return change(func(r *server.Routing) error {
			for i := range r.Balancers {
				if r.Balancers[i].Tag == tag {
					r.Balancers = append(r.Balancers[:i], r.Balancers[i+1:]...)
					forget(r, tag)
					return nil
				}
			}
			return fmt.Errorf("there is no balancer %q", tag)
		})
	case "observatory show":
		asJSON := flags.Bool("json", false, "")
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		return showObservatory(ctx, *config, *asJSON, stdout)
	case "observatory set":
		var subjects stringList
		flags.Var(&subjects, "subject-selector", "")
		probeURL := flags.String("probe-url", "", "")
		probeInterval := flags.String("probe-interval", "", "")
		together := flags.Bool("enable-concurrency", false, "")
		burst := flags.Bool("burst", false, "")
		var ping server.PingConfig
		flags.StringVar(&ping.Destination, "destination", "", "")
		flags.StringVar(&ping.Connectivity, "connectivity", "", "")
		flags.StringVar(&ping.Interval, "interval", "", "")
		flags.IntVar(&ping.Sampling, "sampling", 0, "")
		flags.StringVar(&ping.Timeout, "timeout", "", "")
		flags.StringVar(&ping.HTTPMethod, "http-method", "", "")
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		if len(subjects) == 0 {
			return fmt.Errorf("%w: -subject-selector TAG[,TAG...], the proxies it tries, or how their tags begin", errUsage)
		}
		if *burst && (*probeURL != "" || *probeInterval != "" || *together) || !*burst && ping != (server.PingConfig{}) {
			return fmt.Errorf("%w: with -burst it takes -destination, -connectivity, -interval, -sampling, -timeout and -http-method; without it -probe-url, -probe-interval and -enable-concurrency", errUsage)
		}
		return change(func(r *server.Routing) error {
			r.Observatory, r.BurstObservatory = nil, nil
			if *burst {
				r.BurstObservatory = &server.BurstObservatory{SubjectSelector: split(subjects), PingConfig: ping}
			} else {
				r.Observatory = &server.Observatory{SubjectSelector: split(subjects), ProbeURL: *probeURL, ProbeInterval: *probeInterval, EnableConcurrency: *together}
			}
			return nil
		})
	case "observatory off":
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		return change(func(r *server.Routing) error {
			r.Observatory, r.BurstObservatory = nil, nil
			return nil
		})
	case "rule add":
		var domains, suffixes, ips, lists, ports, protocols, users, sources, ways, attrs, headers stringList
		flags.Var(&domains, "domain", "")
		flags.Var(&suffixes, "domain-suffix", "")
		flags.Var(&ips, "ip", "")
		flags.Var(&lists, "list", "")
		flags.Var(&ports, "port", "")
		flags.Var(&protocols, "protocol", "")
		network := flags.String("network", "", "")
		both := flags.Bool("domain-and-ip", false, "")
		name := flags.String("rule-tag", "", "")
		flags.Var(&users, "user", "")
		flags.Var(&sources, "source-ip", "")
		flags.Var(&ways, "inbound-tag", "")
		flags.Var(&attrs, "attr", "")
		webhook := flags.String("webhook", "", "")
		once := flags.Int("webhook-deduplication", 0, "")
		flags.Var(&headers, "webhook-header", "")
		at := flags.Int("at", 0, "")
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "OUTBOUND"); err != nil {
			return err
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
			RuleTag: *name, DomainAndIP: *both, User: split(users), SourceIP: split(sources), InboundTag: split(ways),
		}
		var err error
		if rule.Attrs, err = pairs("attr", attrs); err != nil {
			return err
		}
		if *webhook != "" {
			rule.Webhook = &server.Webhook{URL: *webhook, Deduplication: *once}
			if rule.Webhook.Headers, err = pairs("webhook-header", headers); err != nil {
				return err
			}
		} else if *once != 0 || len(headers) > 0 {
			return fmt.Errorf("%w: -webhook URL says who is told", errUsage)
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
		f, err := server.ReadFile(*config)
		if err != nil {
			return err
		}
		return change(func(r *server.Routing) error {
			*r = server.Routing{}
			if first := server.NewRouting(f.Exit); first != nil {
				*r = *first
			}
			return nil
		})
	}
	return cli.Bad("there is no command routing %s (want show, outbound add|del, rule add|del, balancer add|del, observatory [show|set|off], default, set or clear)", sub)
}

// forget takes what sends anything to a tag that is no more: it goes nowhere else.
func forget(r *server.Routing, tag string) {
	r.Rules = slices.DeleteFunc(r.Rules, func(rule server.RoutingRule) bool { return rule.Outbound == tag })
	for i := range r.Balancers {
		if r.Balancers[i].FallbackTag == tag {
			r.Balancers[i].FallbackTag = ""
		}
	}
	if r.Default == tag {
		r.Default = ""
	}
}

// pairs reads NAME=VALUE options.
func pairs(option string, list stringList) (map[string]string, error) {
	var out map[string]string
	for _, one := range list {
		name, value, ok := strings.Cut(one, "=")
		if name = strings.TrimSpace(name); !ok || name == "" {
			return nil, fmt.Errorf("%w: -%s NAME=VALUE", errUsage, option)
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = value
	}
	return out, nil
}

// showObservatory prints how the outbounds do that the running server has tried.
func showObservatory(ctx context.Context, path string, asJSON bool, w io.Writer) error {
	f, err := server.ReadFile(path)
	if err != nil {
		return err
	}
	c, err := runningAPI(ctx, path, f)
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("the server does not run, or its API does not answer: only a running server knows how its proxies do")
	}
	var v server.ObservatoryView
	if err := c.do(ctx, http.MethodGet, "/api/routing/observatory", nil, &v); err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	if v.Kind == "" {
		fmt.Fprintln(w, "No observatory: no proxy is tried (routing observatory set).")
	}
	for _, o := range v.Outbounds {
		switch {
		case !o.Tried:
			fmt.Fprintf(w, "%s: not tried yet\n", o.Tag)
		case o.Alive:
			fmt.Fprintf(w, "%s: answers in %.0f ms%s\n", o.Tag, o.DelayMS, pings(o.Pings))
		default:
			fmt.Fprintf(w, "%s: does not answer (%s)%s\n", o.Tag, o.Error, pings(o.Pings))
		}
	}
	for _, b := range v.Balancers {
		if len(b.Now) > 0 {
			fmt.Fprintf(w, "balancer %s: %s\n", b.Tag, strings.Join(b.Now, ", "))
		} else {
			fmt.Fprintf(w, "balancer %s: none of its proxies will do; connections go to %s\n", b.Tag, b.Fallback)
		}
	}
	return nil
}

func pings(p *server.Pings) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf(", %d of its last %d tries failed", p.Fail, p.All)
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

// printRouting shows a routing as people read it.
func printRouting(w io.Writer, r server.Routing) error {
	if r.Plain() {
		_, err := fmt.Fprintln(w, "No routing: every destination is reached from this server directly.")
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
	if len(r.Balancers) > 0 {
		fmt.Fprintln(w, "Balancers, which choose an outbound for each connection:")
		for _, b := range r.Balancers {
			fallback := ""
			if b.FallbackTag != "" {
				fallback = ", or else " + b.FallbackTag
			}
			fmt.Fprintf(w, "  %s: %s of %s%s\n", b.Tag, cmp.Or(b.Strategy.Type, server.StrategyRandom), strings.Join(b.Selector, ", "), fallback)
		}
	}
	if o := r.Observatory; o != nil {
		fmt.Fprintf(w, "An observatory tries: %s\n", strings.Join(o.SubjectSelector, ", "))
	} else if o := r.BurstObservatory; o != nil {
		fmt.Fprintf(w, "A burst observatory tries: %s\n", strings.Join(o.SubjectSelector, ", "))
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
	_, err := fmt.Fprintf(w, "Everything else -> %s\n", def)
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
	if r.DomainAndIP {
		parts = append(parts, "domain and ip both")
	}
	add("list", r.List)
	add("port", r.Port)
	add("protocol", r.Protocol)
	add("user", r.User)
	add("source-ip", r.SourceIP)
	add("inbound-tag", r.InboundTag)
	for _, name := range slices.Sorted(maps.Keys(r.Attrs)) {
		parts = append(parts, "attr "+name+"="+r.Attrs[name])
	}
	if r.Network != "" && r.Network != "tcp,udp" {
		parts = append(parts, "network "+r.Network)
	}
	if len(parts) == 0 {
		parts = append(parts, "everything")
	}
	said := strings.Join(parts, "; ")
	if r.Webhook != nil {
		said += " (told to a webhook)"
	}
	if r.RuleTag != "" {
		said = strconv.Quote(r.RuleTag) + ": " + said
	}
	return said
}
