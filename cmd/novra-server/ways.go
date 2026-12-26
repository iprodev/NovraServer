// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// linksNote is said when a change makes the links given out before wrong.
const linksNote = "The links people have hold the old ways: give them theirs again (novra-server user show NAME -qr)."

// reloadNote is said when a change is made in the file of a server whose
// API does not answer.
const reloadNote = "The server is not reached through its API: if it is running, reload it for it to take this (systemctl reload novra-server)."

// ways is what the ways commands do: through a running server's API,
// where the ways change at once, or in its file.
type ways interface {
	list(ctx context.Context) ([]server.WayView, error)
	add(ctx context.Context, spec server.WaySpec) (server.WayView, error)
	change(ctx context.Context, n int, req server.ChangeWayRequest) (server.WayView, error)
	del(ctx context.Context, n int) error
	setAddress(ctx context.Context, address string, ways bool) error
	// live reports whether changes take effect at once.
	live() bool
}

func (c *apiClient) wayList(ctx context.Context) ([]server.WayView, error) {
	var v []server.WayView
	return v, c.do(ctx, http.MethodGet, "/api/inbounds", nil, &v)
}

// apiWays are the ways of a running server, through its API.
type apiWays struct{ c *apiClient }

func (a apiWays) list(ctx context.Context) ([]server.WayView, error) { return a.c.wayList(ctx) }

func (a apiWays) add(ctx context.Context, spec server.WaySpec) (server.WayView, error) {
	var v server.WayView
	return v, a.c.do(ctx, http.MethodPost, "/api/inbounds", spec, &v)
}

func (a apiWays) change(ctx context.Context, n int, req server.ChangeWayRequest) (server.WayView, error) {
	var v server.WayView
	return v, a.c.do(ctx, http.MethodPatch, "/api/inbounds/"+strconv.Itoa(n), req, &v)
}

func (a apiWays) del(ctx context.Context, n int) error {
	return a.c.do(ctx, http.MethodDelete, "/api/inbounds/"+strconv.Itoa(n), nil, nil)
}

func (a apiWays) setAddress(ctx context.Context, address string, ways bool) error {
	return a.c.do(ctx, http.MethodPut, "/api/address", map[string]any{"address": address, "ways": ways}, nil)
}

func (a apiWays) live() bool { return true }

// fileWays are the ways of a server that is not reached, in its file.
type fileWays struct{ s *server.Server }

func (l fileWays) list(context.Context) ([]server.WayView, error) { return l.s.Ways(), nil }

func (l fileWays) add(_ context.Context, spec server.WaySpec) (server.WayView, error) {
	return l.s.AddWay(spec)
}

func (l fileWays) change(_ context.Context, n int, req server.ChangeWayRequest) (server.WayView, error) {
	return l.s.ChangeWay(n, req)
}

func (l fileWays) del(_ context.Context, n int) error { return l.s.DeleteWay(n) }

func (l fileWays) setAddress(_ context.Context, address string, ways bool) error {
	return l.s.SetAddress(address, ways)
}

func (l fileWays) live() bool { return false }

// waysFor returns the ways of the server whose file is at path: through
// its API where it answers, else in the file.
func waysFor(ctx context.Context, path string) (ways, error) {
	f, err := server.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := runningAPI(ctx, path, f)
	if err != nil {
		return nil, err
	}
	if c != nil {
		return apiWays{c}, nil
	}
	s, err := server.Open(path, nil)
	if err != nil {
		return nil, err
	}
	return fileWays{s}, nil
}

// waysCmd lists the server's ways in, and changes them: new ones, their
// ports, on and off, away; and where clients reach the machine.
func waysCmd(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"list"}, args...)
	}
	sub, args := args[0], args[1:]
	flags := newFlags("ways " + sub)
	config := flags.String("config", server.DefaultFile, "")
	var spec server.WaySpec
	var obfs, plain, h3, allWays *bool
	var peers, clean *string
	var edit wayEdit
	var relay relayFlags
	switch sub {
	case "relay":
		relay.flags(flags)
	case "set":
		edit.flags(flags)
	case "address":
		allWays = flags.Bool("ways", false, "")
	case "add":
		flags.IntVar(&spec.Port, "port", 0, "")
		flags.StringVar(&spec.Target, "target", "", "")
		flags.StringVar(&spec.SSHUser, "ssh-user", "", "")
		flags.StringVar(&spec.Host, "host", "", "")
		flags.StringVar(&spec.Zone, "zone", "", "")
		flags.StringVar(&spec.Ports, "ports", "", "")
		peers = flags.String("peers", "", "")
		clean = flags.String("clean", "", "")
		obfs = flags.Bool("obfs", false, "")
		plain = flags.Bool("plain", false, "")
		h3 = flags.Bool("http3", false, "")
	}
	var err error
	switch sub {
	case "list", "check":
		err = cli.Parse(flags, args, 0, 0, "")
	case "port":
		err = cli.Parse(flags, namesFirst(args, 2), 2, 2, "N PORT")
	case "set":
		err = cli.Parse(flags, namesFirst(args, 1), 1, 1, "N")
	case "off", "on", "del":
		err = cli.Parse(flags, namesFirst(args, 1), 1, 1, "N")
	case "add":
		err = cli.Parse(flags, namesFirst(args, 1), 1, 1, "TYPE")
	case "address":
		err = cli.Parse(flags, namesFirst(args, 1), 0, 1, "[ADDRESS]")
	case "relay":
		err = cli.Parse(flags, namesFirst(args, 3), 1, 3, "N [add [own] | del I]")
	default:
		return cli.Bad("there is no command ways %s (want list, add, set, port, on, off, del, check, address or relay)", sub)
	}
	if err != nil {
		return err
	}
	w, err := waysFor(ctx, *config)
	if err != nil {
		return err
	}
	defer ownMade(*config)
	// done says what a change did, and what is left.
	note := "\n" + linksNote
	done := func(what string) error {
		if w.live() {
			_, err := fmt.Fprintf(stdout, "%s It takes effect now.%s\n", what, note)
			return err
		}
		_, err := fmt.Fprintf(stdout, "%s\n%s%s\n", what, reloadNote, note)
		return err
	}
	switch sub {
	case "list":
		views, err := w.list(ctx)
		if err != nil {
			return err
		}
		return printWays(stdout, views)
	case "check":
		// For the installer: every way that is on, serving.
		if !w.live() {
			return errors.New("the server does not answer on its management API")
		}
		views, err := w.list(ctx)
		if err != nil {
			return err
		}
		failed := 0
		for _, v := range views {
			if v.State == "failed" {
				failed++
				fmt.Fprintf(stdout, "%s on %s cannot listen: %s\n", v.Type, strings.Join(v.Sockets, ", "), v.Error)
			}
		}
		if failed > 0 {
			return fmt.Errorf("%d of the ways in cannot listen; the others are served", failed)
		}
		return nil
	case "add":
		spec.Type = strings.ToLower(flags.Arg(0))
		spec.Obfs, spec.Plain, spec.HTTP3 = *obfs, *plain, *h3
		spec.Peers, spec.Clean = splitList(*peers), splitList(*clean)
		if !slices.Contains(server.WayTypes, spec.Type) {
			return cli.Bad("a way to add is %s", strings.Join(server.WayTypes, ", "))
		}
		v, err := w.add(ctx, spec)
		if err != nil {
			return err
		}
		if err := done(fmt.Sprintf("Added %s on %s. Open the port to this machine.", v.Type, strings.Join(v.Sockets, ", "))); err != nil {
			return err
		}
		if v.Type == server.InboundCDN || v.Type == server.InboundXHTTP && v.Host != "" {
			_, err = fmt.Fprintln(stdout, cdnSteps(v))
		}
		if v.Type == server.InboundTURN {
			_, err = fmt.Fprintln(stdout, "A WebRTC way goes through it once it names it: novra-server ways relay N add own (N, the WebRTC way's number).")
		}
		return err
	case "address":
		if flags.NArg() == 0 {
			f, err := server.ReadFile(*config)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, f.Host())
			return err
		}
		if err := w.setAddress(ctx, flags.Arg(0), *allWays); err != nil {
			return err
		}
		if *allWays {
			return done(fmt.Sprintf("Every way is reached at %s now (but those through a CDN, and DNS ways).", flags.Arg(0)))
		}
		_, err := fmt.Fprintf(stdout, "Ways added from now on are reached at %s; those there are keep their addresses (-ways moves them too).\n", flags.Arg(0))
		return err
	}
	views, err := w.list(ctx)
	if err != nil {
		return err
	}
	n, err := wayNumber(views, flags.Arg(0))
	if err != nil {
		return err
	}
	switch sub {
	case "relay":
		return relayCmd(ctx, w, n, flags, relay, stdout, done)
	case "set":
		req, err := edit.request(flags)
		if err != nil {
			return err
		}
		v, err := w.change(ctx, n, req)
		if err != nil {
			return err
		}
		if req == (server.ChangeWayRequest{BlockAfter: req.BlockAfter, BlockFor: req.BlockFor, DeviceConnections: req.DeviceConnections}) {
			note = "" // no link says it
		}
		return done(fmt.Sprintf("Changed way %d, %s, reached at %s.", n, v.Type, v.Reach))
	case "port":
		port, err := strconv.Atoi(flags.Arg(1))
		if err != nil || port < 1 || port > 65535 {
			return cli.Bad("%q is not a port", flags.Arg(1))
		}
		v, err := w.change(ctx, n, server.ChangeWayRequest{Port: port})
		if err != nil {
			return err
		}
		return done(fmt.Sprintf("Changed: %s on %s.", v.Type, strings.Join(v.Sockets, ", ")))
	case "off", "on":
		disabled := sub == "off"
		v, err := w.change(ctx, n, server.ChangeWayRequest{Disabled: &disabled})
		if err != nil {
			return err
		}
		return done(fmt.Sprintf("Way %d, %s, is %s.", n, v.Type, sub))
	}
	if err := w.del(ctx, n); err != nil {
		return err
	}
	return done(fmt.Sprintf("Removed way %d.", n))
}

// printWays lists the ways in, numbered as the commands take them.
func printWays(w io.Writer, views []server.WayView) error {
	if len(views) == 0 {
		_, err := fmt.Fprintln(w, "No way in yet: novra-server ways add TYPE (or in NovraPanel).")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "N\tWAY\tLISTENS ON\tCLIENTS REACH\t")
	for _, v := range views {
		reach := v.Reach
		if v.Host != "" {
			reach += " (through the CDN" + echSaid(v.ECH) + ")"
		}
		if v.Plain {
			reach += " (plain HTTP, no TLS)"
		}
		if v.HTTP3 {
			reach += " (and HTTP/3)"
		}
		if len(v.Relays) > 0 {
			reach += fmt.Sprintf(" (and through %d relays)", len(v.Relays))
		}
		state := v.State
		if v.Disabled {
			state = "off"
		}
		if v.State == "failed" {
			state = "failed: " + v.Error
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", v.N, v.Type, strings.Join(v.Sockets, ", "), reach, state)
	}
	return tw.Flush()
}

// echSaid says, for a way through a CDN, whether the CDN takes its name
// encrypted, as its DNS record says; for one with several names, how many.
// Nothing before the server has looked.
func echSaid(names []server.ECHStatus) string {
	on, failed := 0, 0
	for _, st := range names {
		switch st.State {
		case server.ECHOn:
			on++
		case server.ECHFailed:
			failed++
		}
	}
	switch {
	case len(names) == 0:
		return ""
	case on == len(names):
		return ", ECH on"
	case on > 0:
		return fmt.Sprintf(", ECH on for %d of its %d names", on, len(names))
	case failed > 0:
		return ", ECH not known: its DNS record could not be looked up"
	}
	return ", ECH off"
}

// wayNumber finds a way by its number, or by its type where it is the
// only one of it.
func wayNumber(views []server.WayView, which string) (int, error) {
	if n, err := strconv.Atoi(which); err == nil {
		if n < 1 || n > len(views) {
			return 0, fmt.Errorf("there is no way %d (novra-server ways lists them)", n)
		}
		return n, nil
	}
	found := 0
	for _, v := range views {
		if v.Type == which {
			if found > 0 {
				return 0, fmt.Errorf("there are several %s ways: give its number (novra-server ways lists them)", which)
			}
			found = v.N
		}
	}
	if found == 0 {
		return 0, fmt.Errorf("there is no %s way", which)
	}
	return found, nil
}

// wayEdit is what ways set takes: each setting given is changed, and ""
// takes it back to its default.
type wayEdit struct {
	strings                          map[string]*string
	stealth, obfs, noObfs, newSecret *bool
	h3, noH3                         *bool
	direct, noDirect                 *bool
	blockAfter, blockFor             *int
	deviceConns                      *int
}

// The settings of a way ways set changes, by flag.
var wayStrings = []string{"address", "name", "host", "path", "mode", "target", "server-names", "decoy", "fingerprint", "forms", "http3-first", "zone", "resolvers", "record", "ports", "ssh-user", "banner", "peers", "clean"}

func (e *wayEdit) flags(fs *flag.FlagSet) {
	e.strings = map[string]*string{}
	for _, name := range wayStrings {
		e.strings[name] = fs.String(name, "", "")
	}
	e.stealth = fs.Bool("stealth", false, "")
	e.obfs = fs.Bool("obfs", false, "")
	e.noObfs = fs.Bool("no-obfs", false, "")
	e.newSecret = fs.Bool("new-secret", false, "")
	e.h3 = fs.Bool("http3", false, "")
	e.noH3 = fs.Bool("no-http3", false, "")
	e.direct = fs.Bool("direct", false, "")
	e.noDirect = fs.Bool("no-direct", false, "")
	e.blockAfter = fs.Int("block-after", 0, "")
	e.blockFor = fs.Int("block-for", 0, "")
	e.deviceConns = fs.Int("device-connections", 0, "")
}

func (e *wayEdit) request(fs *flag.FlagSet) (server.ChangeWayRequest, error) {
	var req server.ChangeWayRequest
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	str := func(name string) *string {
		if !given[name] {
			return nil
		}
		return e.strings[name]
	}
	list := func(name string) *[]string {
		if !given[name] {
			return nil
		}
		var out []string
		for _, x := range strings.Split(*e.strings[name], ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
		return &out
	}
	req.Address, req.Name, req.Host, req.Path, req.Mode = str("address"), str("name"), str("host"), str("path"), str("mode")
	req.Target, req.Decoy, req.Fingerprint, req.Zone = str("target"), str("decoy"), str("fingerprint"), str("zone")
	req.Record, req.Ports, req.SSHUser, req.Banner = str("record"), str("ports"), str("ssh-user"), str("banner")
	req.ServerNames, req.Forms, req.Resolvers, req.Peers = list("server-names"), list("forms"), list("resolvers"), list("peers")
	req.Clean, req.HTTP3First = list("clean"), list("http3-first")
	if given["stealth"] {
		req.Stealth = e.stealth
	}
	if *e.obfs && *e.noObfs {
		return req, cli.Bad("give -obfs or -no-obfs, not both")
	}
	if *e.obfs || *e.noObfs {
		on := *e.obfs
		req.Obfs = &on
	}
	if *e.h3 && *e.noH3 {
		return req, cli.Bad("give -http3 or -no-http3, not both")
	}
	if *e.h3 || *e.noH3 {
		on := *e.h3
		req.HTTP3 = &on
	}
	if *e.direct && *e.noDirect {
		return req, cli.Bad("give -direct or -no-direct, not both")
	}
	if *e.direct || *e.noDirect {
		on := *e.direct
		req.Direct = &on
	}
	if given["block-after"] {
		req.BlockAfter = e.blockAfter
	}
	if given["block-for"] {
		req.BlockFor = e.blockFor
	}
	if given["device-connections"] {
		req.DeviceConnections = e.deviceConns
	}
	req.NewSecret = *e.newSecret
	if len(given) == 0 || (len(given) == 1 && given["config"]) {
		return req, cli.Bad("nothing to change: give what to change, as -address vpn.example.org")
	}
	return req, nil
}

// cdnSteps says what Cloudflare needs for a way it reaches: clients come
// to it on 443, and it must come on to the way's port, speaking what the
// way speaks.
func cdnSteps(v server.WayView) string {
	ssl, usual := "Flexible", 80
	if v.Certificate != "" {
		ssl, usual = "Full", 443
	}
	var b strings.Builder
	fmt.Fprintf(&b, "At Cloudflare:\n")
	fmt.Fprintf(&b, "  DNS: %s to this machine's address, proxied.\n", v.Host)
	fmt.Fprintf(&b, "  Rules > Configuration Rules: hostname %s, SSL %s", v.Host, ssl)
	if ssl == "Flexible" {
		b.WriteString(" (with Full it comes to port 443 and fails with error 525)")
	}
	b.WriteString(".\n")
	if v.Port != usual {
		fmt.Fprintf(&b, "  Rules > Origin Rules: hostname %s, destination port %d.\n", v.Host, v.Port)
	}
	fmt.Fprintf(&b, "  Then https://%s in a browser, with no port, shows a page, not an error", v.Host)
	if ssl == "Flexible" {
		b.WriteString(" (Flexible holds on 443 alone: on another port Cloudflare uses Full)")
	}
	b.WriteString(".\n")
	b.WriteString("  SSL/TLS > Edge Certificates > Encrypted ClientHello (ECH): on (on a free plan it is): the links\n")
	b.WriteString("  then have a way on which Cloudflare's name is seen, not yours.")
	return b.String()
}

// splitList reads a list given as "a,b", nil if empty.
func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// relayFlags are what ways relay N add takes.
type relayFlags struct {
	urls, username, credential, secret, cfKey, cfToken *string
}

func (r *relayFlags) flags(fs *flag.FlagSet) {
	r.urls = fs.String("urls", "", "")
	r.username = fs.String("username", "", "")
	r.credential = fs.String("credential", "", "")
	r.secret = fs.String("secret", "", "")
	r.cfKey = fs.String("cloudflare-key", "", "")
	r.cfToken = fs.String("cloudflare-token", "", "")
}

// relayCmd lists, adds and removes the relays of WebRTC way n.
func relayCmd(ctx context.Context, w ways, n int, flags *flag.FlagSet, rf relayFlags, stdout io.Writer, done func(string) error) error {
	views, err := w.list(ctx)
	if err != nil {
		return err
	}
	v := views[n-1]
	if v.Type != server.InboundWebRTC {
		return cli.Bad("way %d is %s: relays are for WebRTC ways", n, v.Type)
	}
	relays := v.Relays
	switch flags.Arg(1) {
	case "":
		if len(relays) == 0 {
			_, err := fmt.Fprintf(stdout, "Way %d has no relay: novra-server ways relay %d add own (or -urls, or -cloudflare-key).\n", n, n)
			return err
		}
		for i, r := range relays {
			fmt.Fprintf(stdout, "%d  %s\n", i+1, relayLine(r))
		}
		return nil
	case "add":
		r := server.Relay{Own: flags.Arg(2) == "own", URLs: splitList(*rf.urls), Username: *rf.username, Credential: *rf.credential,
			Secret: *rf.secret, CloudflareKey: *rf.cfKey, CloudflareToken: *rf.cfToken}
		if flags.Arg(2) != "" && flags.Arg(2) != "own" {
			return cli.Bad("ways relay N add own, or add with -urls, or with -cloudflare-key and -cloudflare-token")
		}
		relays = append(relays, r)
	case "del":
		i, err := strconv.Atoi(flags.Arg(2))
		if err != nil || i < 1 || i > len(relays) {
			return cli.Bad("there is no relay %q of way %d (novra-server ways relay %d lists them)", flags.Arg(2), n, n)
		}
		relays = append(relays[:i-1:i-1], relays[i:]...)
	default:
		return cli.Bad("ways relay N, ways relay N add, or ways relay N del I")
	}
	if relays == nil {
		relays = []server.Relay{}
	}
	if _, err := w.change(ctx, n, server.ChangeWayRequest{Relays: &relays}); err != nil {
		return err
	}
	return done(fmt.Sprintf("Way %d, webrtc, has %d relays.", n, len(relays)))
}

// relayLine says what a relay is, its secrets left out.
func relayLine(r server.Relay) string {
	switch {
	case r.Own:
		return "this server's own TURN way"
	case r.CloudflareKey != "":
		return "Cloudflare's TURN, key " + r.CloudflareKey
	case r.Secret != "":
		return strings.Join(r.URLs, " ") + " (credentials made with its secret)"
	}
	return strings.Join(r.URLs, " ") + " (as " + r.Username + ")"
}
