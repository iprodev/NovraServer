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

## Running a server

The server is a machine outside the censored network, a VPS for example. Point an `NS` record for the
tunnel zone, for example `t.example.com`, at a name that resolves to the
server, open port 53 for UDP and TCP, then:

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
through the tunnel (`go test -short ./...` leaves that out).

## Licence

Copyright © 2026 The Novra Authors.

Novra is free software under the [GNU Affero General Public License v3.0 or
later](LICENSE). You may use, study, change and share it. If you distribute it,
or run a modified version that others use over a network (for example a
modified `novra-server`), you must offer them the source code of your version
under the same licence.
