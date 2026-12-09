# Novra Server

**English** · [فارسی](README.fa.md)

`novra-server` is the server side of [Novra](https://github.com/iprodev/Novra), which gets people onto
the open internet from heavily censored networks — even during shutdowns
when the only thing still leaving the country is DNS through domestic
resolvers. It runs on a machine outside the censored network, answers DNS
for a zone of its own, and carries its clients' traffic on from there. It is
one static program with no configuration file.

Novra is three repositories:

| Repository | What it is |
|------------|------------|
| [NovraCore](https://github.com/iprodev/NovraCore) | the engine, the command line client `novra` and its service `novrad` |
| **NovraServer** (this one) | `novra-server`, the program a server's operator runs |
| [Novra](https://github.com/iprodev/Novra) | the Android app |

The tunnel itself, both ends of it, is in the core, where each change to one
end is tested against the other. This repository puts a command line on the
core's server side, and tests the result against the real client.

## Download

Every release on the [Releases page](https://github.com/iprodev/NovraServer/releases) has static binaries
for Linux (including MIPS routers), Windows, macOS and Android, with SHA-256
checksums in `sha256sums.txt`. A 64-bit Linux server takes
`novra-server-linux-amd64` (or `-arm64`):

```sh
curl -LO https://github.com/iprodev/NovraServer/releases/latest/download/novra-server-linux-amd64
chmod +x novra-server-linux-amd64
```

## Setting up a server

The server is a machine outside the censored network, a VPS for example,
and it needs a domain whose DNS records you can change. On the machine:

```sh
curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh |
  sudo sh -s -- -zone t.example.com
```

`t.example.com` is the tunnel's zone: a name under your domain that is used
for nothing else. The installer fetches the newest release and compares it
with the release's checksums, makes the server's key, and runs
`novra-server` as a systemd service that starts with the machine, under a
user of its own. Then it prints what is left for you to do, with your
values filled in:

1. Open port 53, for UDP and TCP, to the machine.
2. Where the domain's DNS is kept, make two records: an `A` record that
   gives a name to the machine, and an `NS` record that hands the zone to
   that name.

   ```
   ns-t.example.com.   A    203.0.113.5
   t.example.com.      NS   ns-t.example.com.
   ```
3. Give people the `novra://` link it prints.

The same command, run again, brings the server to the newest release. The
key is kept, so the links people have go on working; and if the new program
does not start, the one that was running is put back.

| Option            | What it does                                                        |
|-------------------|---------------------------------------------------------------------|
| `-zone ZONE`      | the tunnel's zone                                                   |
| `-resolver ADDR`  | a resolver for the link that is printed; may be given more than once (`8.8.8.8` and `1.1.1.1` if not given) |
| `-version vX.Y.Z` | the release to install, if not the latest                           |
| `-from URL`       | where the release's files are, if not on GitHub                     |
| `-binary FILE`    | install this file instead of fetching a release                     |
| `-listen ADDR`    | the address to answer DNS on                                        |
| `-- ARGUMENTS`    | more arguments for `novra-server run`, for example `-- -allow-ports 80,443` |
| `-uninstall`      | remove the service and the program; the key stays                   |
| `-uninstall -purge` | remove the key and the user as well                               |

What it puts on the machine is the program in `/usr/local/bin`, the key in
`/etc/novra-server/server.key`, the user `novra-server` and one systemd
unit. It opens no port in any firewall and changes no other service: where
the machine's own resolver has port 53 on loopback, as the one of systemd
does, the server answers on the machine's address and leaves that resolver
alone, and where another DNS server has the port, the installer says so and
stops. The service may read its key and not change it, and the rest of the
machine's files are read-only to it.

The installer is tried in this repository's workflow on Ubuntu 22.04 and
24.04, on x86-64 and ARM: a machine is set up with it, and the real client
connects with the link it printed. Other systems with systemd should take
it the same way and have not been tried.

## Running it by hand

On a machine without systemd, or to run the server your own way: point the
zone at the machine with the two records above, open port 53 for UDP and
TCP, then:

```sh
novra-server keygen -key server.key
novra-server run -zone t.example.com -key server.key
```

The key file holds the server's private key and is never overwritten;
`novra-server pubkey -key server.key` prints its public key again.

## Making links

A client needs a `novra://` link: it holds the zone, the server's public
key, and the resolvers to send queries through. Make one, listing the resolvers its users should try:

```sh
novra-server link -zone t.example.com -key server.key -resolver 8.8.8.8 -resolver 1.1.1.1
```

The installer prints such a link; on a server it set up, the key is
`/etc/novra-server/server.key`, and making more links is a matter for root.
People inside a censored network need the resolvers that answer there.

A resolver can be reached in four ways. Mix them freely; the client uses
whichever answer best:

| Resolver                                  | Reached over                  |
|-------------------------------------------|-------------------------------|
| `192.0.2.1`                               | UDP                           |
| `tcp://192.0.2.1`                         | TCP                           |
| `tls://192.0.2.1`                         | DNS over TLS                  |
| `tls://dns.example#192.0.2.1`             | DNS over TLS, by name         |
| `https://192.0.2.1/dns-query`             | DNS over HTTPS                |
| `https://dns.example/dns-query#192.0.2.1` | DNS over HTTPS, by name       |

A resolver given by name needs its IP address after `#`: Novra never looks
names up through the system, where the answer may be forged.

**Looking less like a tunnel.** Add `-stealth` when making the link, and the
client's queries get names about half as long, in labels of no fixed length.
Downloads are hardly affected; uploads are several times slower. With
`-record aaaa`, answers come as IPv6 addresses instead of text records, which
gets through resolvers that block or throttle TXT, at about half the download
speed. The server needs no setting for either.

`-name` gives the profile the name people see in their client.

**An existing dnstt server.** Novra speaks dnstt's wire format in both
directions. A link for a stock dnstt server that forwards to a SOCKS5 proxy
is made with `-protocol dnstt -exit socks5 -pubkey <its public key>`, and
`novra-server run -protocol dnstt` serves stock dnstt clients.

## What the server does with a connection

By default (`-mode relay`) it connects wherever the client asks. Two flags
narrow that: `-allow-ports 80,443` allows only those ports, and addresses on
the server's own network (loopback, private and the like) are refused unless
`-allow-private` is given.

With `-mode pipe -upstream HOST:PORT` every connection goes to one place
instead, a SOCKS5 proxy for example; links for such a server are made with
`-exit socks5`.

`-listen` changes the address DNS is answered on (`:53`, on UDP and TCP),
and `-v` logs more. `novra-server help` prints every command.

## Clients

People connect with the command line client from
[NovraCore](https://github.com/iprodev/NovraCore) (`novra connect 'novra://…'`) or with
[the Android app](https://github.com/iprodev/Novra), by pasting the link.

## Building

Requires Go (version in [`go.mod`](go.mod)). No C toolchain is needed.

```sh
make            # checks, tests, and a build into ./bin
make cross      # static binaries for every release target into ./dist
```

The server is built on the core as a Go module, at the version `go.mod`
names; `novra-server version` says which. The tests build `novra-server` and
that core's client `novra`, start one against the other, and send a download
through the tunnel (`go test -short ./...` leaves that out). The installer's
test sets a real machine up and so runs only where it is asked to, as root:
`NOVRA_INSTALL_TEST=1 go test -run '^TestInstaller$' ./internal/e2e`.

## Licence

Copyright © 2026 The Novra Authors.

Novra is free software under the [GNU Affero General Public License v3.0 or
later](LICENSE). You may use, study, change and share it. If you distribute it,
or run a modified version that others use over a network (for example a
modified `novra-server`), you must offer them the source code of your version
under the same licence.
