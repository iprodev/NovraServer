// SPDX-License-Identifier: AGPL-3.0-or-later

// Command novra-server runs the server side of a Novra DNS tunnel. The
// tunnel itself, both ends of it, is in the core
// (github.com/iprodev/novracore); this is the program a server's operator
// runs: its command line, its key file, and the links it hands out.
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
  novra-server version
  novra-server keygen -key FILE
      create a private key file and print its public key
  novra-server pubkey -key FILE
      print the public key of a private key file
  novra-server link -zone ZONE (-key FILE | -pubkey HEX) -resolver ADDR [-resolver ADDR...]
                    [-protocol novra|dnstt] [-exit relay|socks5] [-name NAME] [-stealth]
                    [-record txt|aaaa]
      print a novra:// link for clients; a resolver is an IP address for
      DNS over UDP, or tcp://IP, tls://IP, tls://NAME#IP, https://IP/PATH or
      https://NAME/PATH#IP. With -stealth the client's queries look less
      like a tunnel's and carry less, and with -record aaaa answers come
      as IPv6 addresses instead of text; the server needs no setting for
      either
  novra-server run -zone ZONE -key FILE [-listen :53] [-protocol novra|dnstt]
                   [-mode relay|pipe] [-upstream HOST:PORT] [-allow-ports 80,443]
                   [-allow-private] [-v]
      serve the tunnel, on UDP and TCP
`

// errUsage marks errors caused by wrong arguments; they exit with status 2,
// after the part of the usage text they are about and the reason.
var errUsage = cli.ErrUsage

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
	case "help", "-h", "--help":
		_, err := fmt.Fprint(stdout, usage)
		return err
	}
	return cli.Bad("there is no command %q", cmd)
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
	protocol := fs.String("protocol", server.ProtocolNovra, "")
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
		Name: *name, Zone: *zone, PublicKey: pub, Protocol: *protocol,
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
	zone := fs.String("zone", "", "")
	keyFile := fs.String("key", "", "")
	listen := fs.String("listen", ":53", "")
	protocol := fs.String("protocol", server.ProtocolNovra, "")
	mode := fs.String("mode", server.ModeRelay, "")
	upstream := fs.String("upstream", "", "")
	allowPorts := fs.String("allow-ports", "", "")
	allowPrivate := fs.Bool("allow-private", false, "")
	verbose := fs.Bool("v", false, "")
	if err := parse(fs, args); err != nil {
		return err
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
		Protocol:   *protocol,
		Mode:       *mode,
		Upstream:   *upstream,
		Policy:     server.Policy{AllowPrivate: *allowPrivate, Ports: ports},
		Logger:     slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})),
	})
}
