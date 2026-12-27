// SPDX-License-Identifier: AGPL-3.0-or-later

// Command novra-server runs a Novra server: its ways in (TLS, reality, CDN,
// QUIC and DNS), its
// users, and the links it hands out. The protocol itself, both ends of it,
// is in the core (github.com/iprodev/novracore); this is the program a
// server's operator runs: its command line, around the server's
// configuration file.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// What this build is: set when it is built (the Makefile says how).
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// core is the module the server's side of the tunnel comes from.
const core = "github.com/iprodev/novracore"

// about says which novra-server this is, and which version of the core it
// was built on: the protocol is the core's, so that is the version a
// client's has to get along with.
func about() string {
	on := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == core {
				on = dep.Version
				if dep.Replace != nil {
					on = "a local copy"
				}
			}
		}
	}
	return fmt.Sprintf("novra-server %s (commit %s, built %s, core %s)", version, commit, date, on)
}

const usage = `usage:
  novra-server
      at a terminal, the menu: users, ways in, routing, certificates, the
      panel and the service, by number
  novra-server menu [-config FILE]
  novra-server start | stop | restart | reload | status
      the server's service (reload: it reads its file again)
  novra-server enable | disable
      start it with the machine, or not
  novra-server log [-n LINES] [-f]
      what it wrote last (50 lines), and with -f what it writes next
  novra-server update [vX.Y.Z]
      bring it to the latest release, or to the one named; the key, the
      configuration and the users stay
  novra-server uninstall [-purge] [-yes]
      remove it; with -purge its key, configuration and users too
  novra-server version
  novra-server init [-config FILE] [-zone ZONE] [-resolver ADDR...] [-name NAME]
                    [-address ADDR] [-no-tls] [-acme] [-decoy HOST:PORT]
                    [-reality-target HOST[:PORT] [-reality-name NAME...] [-reality-listen ADDR]]
                    [-cdn-host NAME [-cdn-path PATH] [-cdn-listen ADDR] [-cdn-address HOST:PORT] [-cdn-tls]]
                    [-quic [-quic-listen ADDR] [-quic-ports FIRST-LAST] [-quic-obfs]]
                    [-xhttp [-xhttp-listen ADDR] [-xhttp-path PATH] [-xhttp-host NAME] [-xhttp-mode packet-up|stream-up]]
                    [-ssh [-ssh-listen ADDR] [-ssh-user NAME]] [-webrtc [-webrtc-listen ADDR]]
                    [-forms whole,pieces,sni]
                    [-certificate FILE -certificate-key FILE]
                    [-user NAME] [-keyless] [-key FILE] [-api ADDR|off] [-qr]
      write a first configuration: the server's key, a certificate of its
      own, the management API on the loopback, a first user, whose link it
      prints, and the ways in asked for: over DNS for -zone; over TLS for
      -name or -address (not with -no-tls); reality, in front of the real
      site -reality-target (on :8443 when TLS has 443, else on 443);
      through a CDN for the name -cdn-host, which the CDN serves the server
      under (plain HTTP on :80, as Cloudflare's flexible mode sends it,
      unless -cdn-tls; the WebSocket's path is made at random); QUIC on UDP
      443, also on the ports -quic-ports, its packets scrambled with a
      password made at random with -quic-obfs; XHTTP, over HTTP/2 on :2053
      (on :8080 in plain HTTP behind a CDN for -xhttp-host); SSH, a real SSH
      handshake that greets as OpenSSH does, on :2222; WebRTC, a data channel
      to a server that answers as a media server does, on UDP 7882. Each way
      over TLS is
      offered in the forms of -forms (all three if not given): the
      handshake whole, in pieces, and in tiny pieces over the name.
      -certificate and -certificate-key: a certificate from files (one from
      Let's Encrypt, say) for every way that has one.
      It never overwrites a configuration
  novra-server init -bare -address HOST [-config FILE] [-api ADDR] [-key FILE]
      a configuration with no way in and no user: the management API alone,
      through which NovraPanel (or novra-server ways add, user add) adds
      them; HOST is where clients will reach this machine
  novra-server run [-config FILE] [-v]
      serve what the configuration says (/etc/novra-server/config.json
      unless -config names another); SIGHUP reads it again
  novra-server user add NAME [-quota 50GB] [-days 30 | -expires DATE] [-devices N] [-note TEXT] [-qr]
  novra-server user list
  novra-server user show NAME [-qr]
  novra-server user set NAME [-quota Q] [-days N | -expires DATE|never] [-on | -off]
                        [-devices N] [-reset] [-new-key] [-note TEXT]
  novra-server user del NAME
      the users and their links (with -qr, as a QR code too): through the
      running server where it answers, else in the file; each takes -config.
      -devices: how many of the user's devices may be connected at once (0:
      any number); one more is turned away and told why. list and show say
      which are connected, over which ways, from where
  novra-server panel [-config FILE] [-listen PORT|ADDR] [-address HOST] [-off]
      let NovraPanel manage this server: the management API on every address
      (on its port, or -listen), over HTTPS with a certificate of its own;
      prints the line to paste into the panel (novra-api://...), which holds
      the token: keep it to yourself. -off puts the API back on the loopback
      with a new token. Restart the server after a change
  novra-server join ADDRESS [-config FILE] [-name NAME] [-address HOST] [-line LINE]
      hand this server to a NovraPanel, by the address its Add server gave
      (https://…/join/…, used once): the panel is sent what it needs to
      manage the server, reaches it, and says whether it took it.
      install.sh -join does this as it installs
  novra-server api [-config FILE] [-listen ADDR]
      where the management API listens; -listen moves it, as where something
      else has taken its port. Restart the server after a change
  novra-server ways [list] | port N PORT | off N | on N | del N | check
  novra-server ways add tls|reality|xhttp|quic|webrtc|ssh|scrambled|cdn|dns|turn [-port PORT] [-target SITE]
                    [-ssh-user NAME] [-host NAME] [-zone ZONE] [-ports A-B] [-obfs] [-plain]
                    [-http3] [-peers A,B] [-clean IP,IP]
  novra-server ways set N [-address HOST[:PORT]] [-name NAME] [-host NAME] [-path PATH]
                    [-mode M] [-target SITE] [-server-names A,B] [-decoy HOST:PORT]
                    [-fingerprint F] [-forms ech,whole,pieces,sni,decoy,oob,split,disorder,records|whole,stun,dns|whole,uneven]
                    [-zone Z]
                    [-resolvers A,B] [-record R] [-stealth] [-direct | -no-direct]
                    [-ports A-B] [-obfs | -no-obfs] [-ssh-user U] [-banner B]
                    [-new-secret] [-http3 | -no-http3] [-http3-first stun,dns,whole]
                    [-peers A,B] [-clean IP,IP] [-block-after N] [-block-for SECONDS]
                    [-device-connections N]
  novra-server ways relay N [add own | add -urls U,U (-username U -credential C | -secret S)
                    | add -cloudflare-key K -cloudflare-token T | del I]
  novra-server ways address [HOST [-ways]]
      the ways in, numbered as list shows them, with how each fares; a new
      one on a free port. Through the running server where it answers, and
      then at once; else in the file. check fails if a way cannot listen.
      add xhttp -plain: plain web requests, without TLS (on port 80 if free;
      what they carry is still sealed). -http3: over HTTP/3 as well, QUIC
      on the same port over UDP (open it too), as sites that offer it.
      add webrtc: a WebRTC data channel, as to a media server, on UDP (open
      it); phones use their own browser's WebRTC. -new-secret gives a way
      a new SSH password, a WebRTC way a new ICE name and password, or a
      scrambled one a new secret.
      add scrambled: experimental; TCP scrambled under a secret in the
      link, as a QUIC way with -obfs is: random from the first byte to the
      last, and no answer to who has not the secret. Off unless added.
      add turn: a TURN relay on UDP and TCP 3478 (open both), for WebRTC
      ways: this server's, and other servers' whose addresses -peers gives.
      relay: the relays a WebRTC way is also reached through, each a way
      of its own in the links: this server's TURN way (own); another TURN
      server by its URLs and credentials, or the secret users' credentials
      are made with (another Novra server's TURN way, coturn's
      static-auth-secret); or Cloudflare's TURN, by a TURN key's id and
      API token (each user's credentials are asked of Cloudflare).
      set changes a way's settings ("" takes one back to its default).
      -direct on a DNS way: links say this server's own address, and
      clients ask it itself on port 53 beside the resolvers, under other
      sites' names; so it is unless the server is behind a CDN alone,
      and -no-direct has them not.
      -forms on a QUIC way: what each port is sent first, each form a way
      of its own in the links: whole (nothing, alone if not given), stun
      (a STUN request, as a video call begins), dns (a DNS query).
      -http3-first on an xhttp way: the same over HTTP/3, each a way of its
      own in the links too: stun, dns, whole; stun and whole if not given.
      -forms on a scrambled way: whole (its first form, all of it random;
      alone if not given), uneven (its second: the first packet has few of
      its bits set, or many, where what is random has half, for a filter
      that stops what looks random, as China's was seen to). The server
      reads both on the one port; for China give uneven a way of its own,
      for there a port where one connection was stopped stays shut to that
      client for some minutes.
      -forms on a way through a CDN: ech as well, the name encrypted, so
      that the CDN's own is seen on the way; it is in the links where the
      name's DNS record says the CDN takes it so (list says whether it
      does), unless -forms leaves it out. And five for a network that stops
      a connection by the name it shows: decoy, another name seen first, in
      a message that does not reach the server; oob, a byte of the name
      marked urgent; and, for a filter that does not put the first message
      together as the server does, split, its first two bytes in a packet of
      their own, disorder, its beginning lost on the way and sent again
      after the rest, and records, in two records of TLS. Apps try them only
      where the network stopped the way; all are in the links unless -forms
      leaves them out. Which names, and more, is "cdn" in the file
      (NovraPanel sets it: Settings, CDN and TLS ways).
      -forms on a way over TLS straight to the server (tls, xhttp): the same,
      but for ech; without a name to show (-name, or an address that is
      one) those that are not about it: whole, split, records, pieces.
      -forms on reality: whole, pieces and sni if not given; split, disorder
      and records too, where they are named.
      -clean, on a way through a CDN (cdn, or xhttp with -host): addresses
      of the CDN that clients try before its name.
      -block-after and -block-for on an ssh way: after how many wrong
      passwords within an hour new connections from an address are closed as
      they come, and for how many seconds; 3 and 3600 if not given (0), and
      -block-after -1 for never. An address a user was connected from in
      the last day, by any way, is never closed out.
      -device-connections on any way but turn: how many connections one
      device may have over it at once, for a network that takes many to one
      server for a filter-breaker's; 2 at the least, 0 for any number, as it
      is unless given. Apps are told as they connect and open no more.
      Fewer than 8 make short connections slow (apps use those where the
      network stops each after a few packets); 16 or more for such networks.
      address: where clients reach this machine (a name, which may point
      to IPv4 and IPv6 both, or an address), for the ways added later, and
      with -ways for every way there is.
      A changed way changes the users' links: give them theirs again
  novra-server routing [show [-json]]
  novra-server routing outbound add TAG [-type socks5|http] -server HOST:PORT[,HOST:PORT...]
                                        [-username NAME -password PASS]
  novra-server routing outbound del TAG
  novra-server routing rule add OUTBOUND [-domain D] [-domain-suffix D] [-ip CIDR|geoip:CC]
                                         [-list L] [-port P] [-network tcp|udp]
                                         [-protocol tls|http|quic|bittorrent] [-domain-and-ip]
                                         [-user NAME] [-source-ip CIDR|geoip:CC] [-inbound-tag WAY[:PORT]]
                                         [-attr HEADER=TEXT] [-rule-tag TEXT] [-at N]
                                         [-webhook URL [-webhook-deduplication SECONDS] [-webhook-header NAME=VALUE]]
  novra-server routing rule del N
  novra-server routing balancer add TAG -selector TAG[,TAG...] [-fallback-tag OUTBOUND]
                                        [-strategy random|round_robin|least_ping|least_load]
                                        [-expected N] [-max-rtt 1s] [-tolerance 0.01] [-baseline 100ms]
  novra-server routing balancer del TAG
  novra-server routing observatory [show [-json]]
  novra-server routing observatory set -subject-selector TAG[,TAG...] [-probe-url URL] [-probe-interval 10s] [-enable-concurrency]
  novra-server routing observatory set -burst -subject-selector TAG[,TAG...] [-destination URL] [-connectivity URL]
                                        [-interval 1m] [-sampling 10] [-timeout 5s] [-http-method HEAD]
  novra-server routing observatory off
  novra-server routing default OUTBOUND
  novra-server routing set FILE|-
  novra-server routing clear
      where the server reaches destinations from, as Xray's routing: rules
      send what they fit to an outbound (direct, block, or a proxy: SOCKS5,
      as LightWarp's, or HTTP; several servers used in turn), the first
      rule that fits deciding; everything else goes to the default (direct).
      -domain takes names as Xray writes them: full:NAME (that name alone),
      domain:NAME (it and those under it), keyword:TEXT, regexp:EXPRESSION
      (one alone, or the last of several), dotless:TEXT, geosite:TAG,
      ext:FILE:TAG; -ip takes geoip:CC and ext:FILE:TAG, and any of them
      with ! before it for what is not in it (!geoip:CC). A rule for names
      and for addresses fits either; -domain-and-ip asks for both.
      A rule may ask who wants a site: -user, by name or regexp:EXPRESSION;
      -source-ip, where the device comes from; -inbound-tag, the way it
      comes by (ssh, or ssh:22); and what a plain HTTP request says: -attr
      with a header, :method or :path, and text or an expression.
      -rule-tag names the rule, and the log says when it fits. -webhook has
      a POST sent for each connection it fits, with the keys of Xray's, to
      an address or a Unix socket (/run/x.sock:/path), and for one user
      only once in as many seconds as -webhook-deduplication says.
      A balancer chooses among the proxies whose tags begin with one of
      -selector, for each connection, and stands where an outbound does: at
      random, in turn, the one that answered soonest (least_ping), or the
      steadiest (least_load). The last two go by an observatory, which
      tries proxies all the time: one after another, or, with -burst, each
      at random times, by its last tries together. routing observatory
      shows how they do. Where no proxy will do, the connection goes to
      -fallback-tag, or where everything else goes.
      set: the whole routing as JSON, in Novra's form or in Xray's
      (its routing section, with an observatory).
      Every server begins with two rules: one blocks -protocol bittorrent,
      and one -list private, what is not on the internet (the machine
      itself, the networks around it, and names such as localhost). They
      are rules as any other: rule del takes one away, and rule add block
      -protocol bittorrent -at 1, or -list private -at 2, puts it back.
      clear: as on a new server, with those rules alone
  novra-server udp-fragmentation [allow|never]
      whether a UDP datagram that is larger than the line takes may leave
      the server in fragments (allow, if not given). With never, no fragment
      of UDP leaves it, of its users' or of its own ways, and such a
      datagram is not sent; open connections go by it at once
  novra-server cover [show [-json]]
  novra-server cover set SITE... [-rotate name|days|visit] [-days N]
  novra-server cover add SITE | del SITE | clear
  novra-server cover rotate name|days|visit [-days N]
      web sites (https://name, up to 20) shown as this server's own to
      whoever is not a user, on the TLS, CDN and XHTTP ways with no decoy
      of their own: by the name the server is reached by (each name keeps
      one), every N days the next (7 if not given), or by visitor (an hour
      each). Show only sites that are yours or that you may show. With
      none, a page of the server's own
  novra-server cert get NAME|IP [-email E] [-challenge http|webroot|tls] [-webroot DIR]
                        [-http-port PORT] [-staging] [-use all|tls,xhttp,quic,cdn,api]
  novra-server cert list | renew [-force] | del NAME
      certificates from Let's Encrypt for the server's name or its IP
      address (about six days, renewed by the running server), kept beside
      the configuration; -use puts one in the configuration
  novra-server cert files CERT KEY [-use all|tls,xhttp,quic,cdn,api]
      your own certificate and its key (PEM files), copied beside the
      configuration; -use puts it in the configuration
  novra-server keygen -key FILE
      create a private key file and print its public key
  novra-server pubkey -key FILE
      print the public key of a private key file

  The older way, for servers set up before the configuration file, serves
  DNS alone to links without a user key:
  novra-server run -zone ZONE -key FILE [-listen :53] [-mode relay|pipe]
                   [-upstream HOST:PORT] [-allow-ports 80,443] [-allow-private] [-v]
  novra-server link -zone ZONE (-key FILE | -pubkey HEX) -resolver ADDR [-resolver ADDR...]
                    [-exit relay|socks5] [-name NAME] [-stealth] [-record txt|aaaa|a]
      a resolver is an IP address for DNS over UDP, or tcp://IP, tls://IP,
      tls://NAME#IP, https://IP/PATH or https://NAME/PATH#IP
`

// errUsage marks errors caused by wrong arguments; they exit with status 2,
// after the part of the usage text they are about and the reason.
var errUsage = cli.ErrUsage

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go untilInterrupted(ctx, stop)
	os.Exit(run(ctx, cli.Args(), os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	err := dispatch(ctx, args, stdout, stderr)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		cli.Report(stderr, "novra-server", usage, args, err)
		return 2
	default:
		fmt.Fprintln(stderr, "novra-server:", err)
		return 1
	}
}

func dispatch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		// At a terminal, the menu; otherwise what the commands are.
		if terminal(os.Stdin) && terminal(os.Stdout) {
			return menuCmd(ctx, nil, os.Stdin, stdout, stderr)
		}
		return errUsage
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "version":
		_, err := fmt.Fprintln(stdout, about())
		return err
	case "keygen":
		return keygen(args, stdout)
	case "pubkey":
		return pubkey(args, stdout)
	case "link":
		return link(args, stdout)
	case "run":
		return serve(ctx, args, stderr)
	case "init":
		return initCmd(args, stdout)
	case "user":
		return userCmd(ctx, args, stdout, stderr)
	case "panel":
		return panelCmd(ctx, args, stdout, stderr)
	case "join":
		return joinCmd(ctx, args, stdout, stderr)
	case "update-done":
		return updateDoneCmd(args)
	case "api":
		return apiCmd(args, stdout, stderr)
	case "cert":
		return certCmd(ctx, args, stdout, stderr)
	case "cover":
		return coverCmd(ctx, args, stdout, stderr)
	case "routing":
		return routingCmd(ctx, args, stdout, stderr)
	case "udp-fragmentation":
		return fragmentsCmd(ctx, args, stdout, stderr)
	case "ways":
		return waysCmd(ctx, args, stdout)
	case "menu":
		return menuCmd(ctx, args, os.Stdin, stdout, stderr)
	case "start", "stop", "restart", "reload", "status", "enable", "disable":
		return serviceCmd(cmd, args, stdout, stderr)
	case "log", "logs":
		return logCmd(args, stdout, stderr)
	case "update":
		return updateCmd(ctx, args, stdout, stderr)
	case "uninstall":
		return uninstallCmd(ctx, args, os.Stdin, stdout, stderr)
	case "help", "-h", "--help":
		_, err := fmt.Fprint(stdout, usage)
		return err
	}
	return cli.Bad("there is no command %q", cmd)
}

// namesFirst lets arguments come before the options, as people write them
// (user add ali -quota 50GB): the first n that are not options go to the
// end, where the parser takes them.
func namesFirst(args []string, n int) []string {
	i := 0
	for i < n && i < len(args) && !strings.HasPrefix(args[i], "-") {
		i++
	}
	return append(append([]string(nil), args[i:]...), args[:i]...)
}

// terminal reports whether f is a terminal: a character device, and not
// /dev/null, which is one too.
func terminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(fi, null)
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	return cli.Parse(fs, args, 0, 0, "")
}

func keygen(args []string, stdout io.Writer) error {
	fs := newFlags("keygen")
	keyFile := fs.String("key", "", "")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *keyFile == "" {
		return fmt.Errorf("%w: -key is required", errUsage)
	}
	priv, pub, err := server.GenerateKey()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*keyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err // refuses to overwrite an existing key
	}
	if _, err := fmt.Fprintln(f, server.FormatKey(priv)); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, server.FormatKey(pub))
	return err
}

func readPrivateKey(path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: -key is required", errUsage)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return server.ParseKey(string(b))
}

func pubkey(args []string, stdout io.Writer) error {
	fs := newFlags("pubkey")
	keyFile := fs.String("key", "", "")
	if err := parse(fs, args); err != nil {
		return err
	}
	priv, err := readPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	pub, err := server.PublicKey(priv)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, server.FormatKey(pub))
	return err
}

// stringList collects a repeatable flag.
type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func link(args []string, stdout io.Writer) error {
	fs := newFlags("link")
	var resolvers stringList
	zone := fs.String("zone", "", "")
	keyFile := fs.String("key", "", "")
	pubHex := fs.String("pubkey", "", "")
	exitType := fs.String("exit", server.ExitRelay, "")
	name := fs.String("name", "", "")
	stealth := fs.Bool("stealth", false, "")
	record := fs.String("record", "", "")
	fs.Var(&resolvers, "resolver", "")
	if err := parse(fs, args); err != nil {
		return err
	}

	var pub []byte
	switch {
	case *pubHex != "" && *keyFile != "":
		return fmt.Errorf("%w: give -key or -pubkey, not both", errUsage)
	case *pubHex != "":
		k, err := server.ParseKey(*pubHex)
		if err != nil {
			return err
		}
		pub = k
	default:
		priv, err := readPrivateKey(*keyFile)
		if err != nil {
			return err
		}
		if pub, err = server.PublicKey(priv); err != nil {
			return err
		}
	}

	l, err := server.Link(server.LinkOptions{
		Name: *name, Zone: *zone, PublicKey: pub,
		Exit: *exitType, Resolvers: resolvers, Stealth: *stealth, Record: *record,
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, l)
	return err
}

func parsePorts(s string) ([]uint16, error) {
	if s == "" {
		return nil, nil
	}
	var ports []uint16
	for _, f := range strings.Split(s, ",") {
		n, err := strconv.ParseUint(strings.TrimSpace(f), 10, 16)
		if err != nil || n == 0 {
			return nil, fmt.Errorf("%w: bad port %q in -allow-ports", errUsage, f)
		}
		ports = append(ports, uint16(n))
	}
	return ports, nil
}

func serve(ctx context.Context, args []string, stderr io.Writer) error {
	fs := newFlags("run")
	config := fs.String("config", server.DefaultFile, "")
	zone := fs.String("zone", "", "")
	keyFile := fs.String("key", "", "")
	listen := fs.String("listen", ":53", "")
	mode := fs.String("mode", server.ModeRelay, "")
	upstream := fs.String("upstream", "", "")
	allowPorts := fs.String("allow-ports", "", "")
	allowPrivate := fs.Bool("allow-private", false, "")
	verbose := fs.Bool("v", false, "")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *zone == "" && *keyFile == "" {
		return runFile(ctx, *config, *verbose, stderr)
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["config"] {
		return fmt.Errorf("%w: -config is not used with -zone and -key, the older way", errUsage)
	}
	priv, err := readPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	ports, err := parsePorts(*allowPorts)
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	return server.Run(ctx, server.Config{
		Zone:       *zone,
		Listen:     *listen,
		PrivateKey: priv,
		Mode:       *mode,
		Upstream:   *upstream,
		Policy:     server.Policy{AllowPrivate: *allowPrivate, Ports: ports},
		Logger:     slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})),
	})
}

// runFile serves a configuration file until ctx ends, and reads it again
// at each SIGHUP.
func runFile(ctx context.Context, path string, verbose bool, stderr io.Writer) error {
	f, err := server.ReadFile(path)
	if err != nil {
		return err
	}
	level := f.LogLevel()
	if verbose {
		level = slog.LevelDebug
	}
	// The log is kept for the management API too (a panel shows it), at a
	// level the API can change.
	logs := server.NewLogs(level)
	// The system's own log (journald, under systemd) gets the lines at
	// info and above, never the debug ones, which can be many: those are
	// kept by the server, in the file beside its state, of the size its
	// file says (log_max_mb). -v, at a terminal, shows them too.
	out := slog.LevelInfo
	if verbose {
		out = slog.LevelDebug
	}
	log := slog.New(logs.Handler(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: out})))
	s, err := server.Open(path, log)
	if err != nil {
		return err
	}
	s.SetVersion(version)
	s.UseLogs(logs)
	// Under systemd, which starts the program again whenever it ends, the
	// API can ask for a start again: the server stops as it does at a
	// SIGTERM, and the program ends.
	ctx, again := context.WithCancel(ctx)
	defer again()
	if os.Getenv("INVOCATION_ID") != "" {
		s.SetRestart(again)
	}
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-hup:
				if err := s.Reload(); err != nil {
					log.Error("the configuration could not be read again; the server goes on as it was", "err", err)
				} else {
					log.Info("the configuration was read again")
				}
			}
		}
	}()
	log.Info("starting", "version", about(), "config", path)
	return s.Run(ctx)
}
