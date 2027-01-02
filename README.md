# Novra Server

**English** · [فارسی](README.fa.md)

`novra-server` is the server side of [Novra](https://github.com/iprodev/Novra), which gets people onto
the open internet from heavily censored networks — even during shutdowns
when the only thing still leaving the country is DNS through domestic
resolvers. It runs on a machine outside the censored network and carries
its users' traffic on from there. It is reached in more than one way: over
TLS on port 443, where it looks like an ordinary web site to whoever has no
key, and over DNS for a zone of its own. It has users, each with a key, a
quota and an end date, and counts what each moves. It is one static program
with one configuration file, and a menu for managing it from a phone's
terminal.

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
for Linux (including MIPS routers), Windows and macOS, with SHA-256
checksums in `sha256sums.txt`. A 64-bit Linux server takes
`novra-server-linux-amd64` (or `-arm64`):

```sh
curl -LO https://github.com/iprodev/NovraServer/releases/latest/download/novra-server-linux-amd64
chmod +x novra-server-linux-amd64
```

## Setting up a server

The server is a machine outside the censored network, a VPS for example
(Ubuntu, Debian, Fedora, Rocky, Arch, openSUSE or Alpine). For the way in
over DNS it also needs a domain whose DNS records you can change. On the
machine, as root, one line:

```sh
bash <(curl -Ls https://raw.githubusercontent.com/iprodev/NovraServer/main/install.sh)
```

A release other than the latest: its version after it (`... v0.30.0`). Not
root yet: `sudo -i` first, then the line.

It asks a few questions, each with an answer in brackets that Enter takes:
whether to set the server up here or for NovraPanel alone, this machine's
address as the world reaches it (found by itself, also behind a cloud's
NAT), the server's domain name if one points to it, the certificate of the
ways over TLS (1. Let's Encrypt for the domain name, 2. Let's Encrypt for
the IP address, 3. your own certificate files, 4. its own, the default, which
the links carry the key of), the ways in (tls xhttp ssh quic webrtc), the first
user (`user1`), and whether NovraPanel is to manage it. On a server installed
before it asks whether to bring it up to date, set it up again, or remove
it. What the machine lacks (curl, iproute2, useradd) it installs with the
machine's own package manager; the server runs as a service of systemd, or
of OpenRC on Alpine.

Piped into a shell it asks nothing and takes those answers: ways in over
TLS, XHTTP, SSH, QUIC and WebRTC, each on its usual port or another that is free,
and a first user, `user1`, whose link and QR code it prints:

```sh
curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh | sudo sh
```

Options shape it otherwise:

```sh
curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh |
  sudo sh -s -- -zone t.example.com -user ali
```

`-cert-file FILE -cert-key FILE` gives the ways over TLS your own
certificate; `-yes` asks nothing at a terminal too; `NOVRA_ADDRESS` is this
machine's address where it should not find it itself.

Afterwards `novra-server`, alone at a terminal, opens a menu: users, ways
in, routing, certificates (Let's Encrypt, or your own files), NovraPanel,
and the service. The service as commands:

```
novra-server start | stop | restart | reload | status
novra-server enable | disable          start it with the machine, or not
novra-server log [-n LINES] [-f]       what it wrote last, and with -f next
novra-server update [vX.Y.Z]           the latest release, or the one named
novra-server uninstall [-purge]        remove it; -purge: its key and users too
```

With [NovraPanel](#novrapanel), you do not run this by hand: the panel's
*Add server* gives a line to paste on the new machine, with `-join` and an
address the panel made for it, used once:

```sh
curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh |
  sudo sh -s -- -join 'https://203.0.113.5:7443/…/join/…'
```

The server is installed with the usual ways and no user, and hands itself
to the panel, which reaches it and adds it; the panel then makes the users.
Where the panel cannot reach the server (a provider's firewall in the way),
the installer says which port to open, and prints the line to add it by hand.
`-bare -panel 8090` still installs a server with no way in at all, for the
panel to set up. NovraPanel's own installer installs a server on its machine
too, with `-panel-here`: no user, the management API kept on the loopback,
and the server given to the panel there at once.

Every way takes a port that nothing else on the machine has: where a
website has 443, TLS answers on 8443 (or another that is free), and the
installer says which. A machine that already serves a website, or runs
another proxy, is left as it was.

`t.example.com` is the tunnel's zone: a name under your domain that is used
for nothing else. The way in over DNS is made only with `-zone`.
The installer fetches the newest release and compares it with the release's
checksums, writes the configuration file (the server's key, a certificate
of its own, the way in over TLS on port 443 and over DNS for the zone, the
management API on the machine's loopback, and the first user), and runs
`novra-server` as a systemd service that starts with the machine, under a
user of its own. Then it prints what is left for you to do, with your values
filled in:

1. Open TCP port 443, and port 53 for UDP and TCP, to the machine.
2. Where the domain's DNS is kept, make two records: an `A` record that
   gives a name to the machine, and an `NS` record that hands the zone to
   that name.

   ```
   ns-t.example.com.   A    203.0.113.5
   t.example.com.      NS   ns-t.example.com.
   ```
3. Give the first user the `novra://` link it prints, or let them scan the
   QR code printed under it with the app.

The same command, run again, brings the server to the newest release. The
key, the configuration and the users are kept, so the links people have go
on working; and if the new program does not start, the one that was running
is put back. On a server it set up before the configuration file existed,
it writes one with the old zone and key and lets clients without a user key
in, so that the links given out then keep working, and adds a first user.

At a terminal, run again with no options, it first says which version is
installed and asks what to do: bring it up to date as above, set it up
again from the start with the questions of a first install (what was in
`/etc/novra-server` is kept beside it, in `/etc/novra-server.before-DATE`,
and the users' links stop working), or remove it, with or without its files.
Brought up to date, a management API whose port another program has taken
since moves to a free one (`novra-server api` says where it is, and
`novra-server api -listen 127.0.0.1:PORT` moves it); and a server whose API
cannot listen serves its ways all the same. A way that cannot listen does
not stop the others either: the installer names it, and the server tries it
again every 30 seconds.

| Option            | What it does                                                        |
|-------------------|---------------------------------------------------------------------|
| `-zone ZONE`      | a way in over DNS, for the zone ZONE                                |
| `-name NAME`      | the server's own name, asked for over TLS; without it, clients reach TLS by the machine's address |
| `-no-tls`         | no way in over TLS                                                  |
| `-le`             | a certificate from Let's Encrypt, for `-name` or, without it, for the machine's IP address (short-lived); proven on TCP port 80, or through the files of a website there with `-webroot DIR`; the running server renews it |
| `-webroot DIR`    | with `-le`, where port 80 has a website: its directory              |
| `-email ADDRESS`  | with `-le`, where Let's Encrypt may write                           |
| `-cert-file FILE` | your own certificate for the ways over TLS (PEM, with its chain), copied beside the configuration; with `-cert-key FILE`, its key |
| `-acme`           | a certificate from Let's Encrypt that the TLS way gets for itself on port 443, for `-name` |
| `-reality SITE`   | a way in that shows everyone but the server's clients the real site SITE (`www.example.org:443`), on TCP port 443, or 8443 when TLS has 443 |
| `-cdn NAME`       | a way in through Cloudflare (or another CDN) for NAME, a name of yours the CDN serves, on TCP port 80 |
| `-quic`           | a way in over QUIC, on UDP port 443                                 |
| `-quic-ports A-B` | the QUIC way on UDP ports A to B as well, which the client hops between |
| `-quic-obfs`      | the QUIC way's packets scrambled with a password the link carries   |
| `-xhttp`          | a way in over HTTP/2, as Xray's XHTTP, on TCP port 2053 (or another that is free) |
| `-ssh`            | a way in that is a real SSH connection, as a censor sees it, on TCP port 2222 (or another that is free) |
| `-webrtc`         | a way in that is a WebRTC data channel, as to a media server in a video call, on UDP port 7882 (or another that is free) |
| `-lightwarp N`    | [LightWarp](https://github.com/iprodev/LightWarp) beside the server: N tunnels to Cloudflare WARP, served on 127.0.0.1:40000, for the routing to send the sites that refuse this machine's address to (systemd only); a panel can also install it, check its tunnels and give them new addresses |
| `-yes`            | ask nothing, at a terminal too                                       |
| `-advanced`       | ask, where stdin is not a terminal (`curl ... \| sudo sh -s -- -advanced`) |
| `-panel PORT`     | the management API over HTTPS on TCP port PORT, for [NovraPanel](#novrapanel); prints the line to give the panel |
| `-bare`           | no way in and no user: the server for NovraPanel to set up, its API on the port of `-panel` (8090 if not given); `-name`, if given, is where clients will reach it (its address if not) |
| `-user NAME`      | the first user (`user1` if not given)                               |
| `-resolver ADDR`  | a resolver for the DNS way's links; may be given more than once (`8.8.8.8` and `1.1.1.1` if not given) |
| `-version vX.Y.Z` | the release to install, if not the latest                           |
| `-from URL`       | where the release's files are, if not on GitHub                     |
| `-binary FILE`    | install this file instead of fetching a release                     |
| `-listen ADDR`    | the address to answer DNS on                                        |
| `-tls-listen ADDR` | the address to answer TLS on (`:443`, or another port that is free) |
| `-- ARGUMENTS`    | more arguments for `novra-server init`, for example `-- -allow-ports 80,443` |
| `-uninstall`      | remove the service and the program; the key, the configuration and what users used stay |
| `-uninstall -purge` | remove those and the user as well                                 |

What shapes the configuration is used the first time only; after that,
`novra-server` alone opens the menu, and the commands below do the same.

The other ways in are for networks that block what the first two look like.
With `-reality`, someone who connects without the key, a censor that probes
for example, gets the real site, its certificate and its pages, passed on
from the site itself; pick a large site that is reachable from the censored
network and served over TLS 1.3. With `-cdn`, the clients connect to the
CDN, which carries WebSockets to the machine: at Cloudflare, an `A` record
for NAME with the machine's address, proxied, SSL/TLS set to Flexible for
that name (a Configuration Rule, so the rest of the domain keeps its own;
with Full, Cloudflare comes to port 443 and fails with error 525) and
WebSockets on, as the installer says (where port 80 here is taken, an
Origin Rule sends the name to the port the way has). With `-quic`, open the
UDP ports too. With `-xhttp`, the session goes over HTTP/2 requests: one
long download and uploads beside it, as XHTTP does, which looks like a web
application to whoever watches. With `-ssh`, the client makes a real SSH
connection, greeted as OpenSSH greets, with the server's host key in the
link; the session goes in an SSH channel, so a censor sees SSH, as it does
with GOST's SSH way. Programs that guess passwords come by every SSH port:
after three wrong ones within an hour, new connections from an address are
closed as they come, with nothing said, for an hour. An address a user was
connected from in the last day, by any way, is never closed out, nor one of
a private network. `ways set 3 -block-after 5 -block-for 600` has it be five,
and ten minutes; `-block-after -1`, never. With `-webrtc`, the server answers on one UDP port as
a media server does in a video call (as LiveKit's): ICE, DTLS and a data
channel, which carries the session. The link holds what a browser learns
from an offer and an answer, so there is no signaling: the server's ICE
name and password and its certificate's fingerprint (`webrtc.pem`, beside
the configuration). It answers nothing without the password. On Android
the app opens the channel with its own browser's WebRTC (its WebView), so
every packet is Chrome's; elsewhere the client sets it up as Chrome does.
Open the UDP port.

The ways through a CDN (`-cdn`, and XHTTP with a host) also come in the
links with the server's name encrypted (ECH), where the CDN takes it so: on
the way only the CDN's own name is seen (`cloudflare-ech.com`, for every site
behind Cloudflare). The server looks it up each hour in the name's DNS HTTPS
record, and `ways list` says what it found; at Cloudflare it is under SSL/TLS
› Edge Certificates › Encrypted ClientHello, on by itself on a free plan. A
network may stop ECH too, so the plain ways stay in the links beside it.

A way through a CDN has more forms, for a network that stops a
connection by the name it shows (apps on core v0.83.0; XHTTP's from
v0.84.0 on): `decoy`, where the network sees another site's name first,
in a message that goes far enough to pass the filter and not to the
server (from Android and Linux), and `oob`, where a byte of the name is
marked urgent. Apps on core v0.86.0 know three more, for a filter that
does not put the first message together again as the server does:
`split`, its first two bytes in a packet of their own; `disorder`, cut
in the name, with the beginning lost on the way and sent again after the
rest (not from Windows); and `records`, in two records of TLS, five
bytes in the first. An app tries them only where a connection that
showed its own name was cut, answered with a page of the filter's, or
stopped after its first packets, and keeps what gets through on each
network. A TLS way, and an XHTTP way straight to the server, have them
all too, for apps on core v0.87.0 (older ones go on with the forms they
know): what is stopped at the CDN says nothing of them, nor they of it,
and where the server itself goes silent the app tries the other ways
before them. A way that has no name to show, reached at an address, has
those that are not about one. A reality way, which shows another site's
name, has the last three where it is given them. `ways set N -forms`
leaves them out, or gives them. The names that are shown, clean
addresses, how far the other name goes to the CDN (to the server itself
the app measures it), where the message is cut and the forms' order come
with the app, and can be set for all of a server's users, or for one
network alone: `"cdn"` in the file, `PUT /api/cdn`, or NovraPanel
(*Settings › CDN and TLS ways*).

An XHTTP way can also go without TLS: `novra-server ways add xhttp -plain`
(or the panel) puts one on port 80, or another port of plain web sites if
that is taken. A filter that stops TLS to the server but lets plain web
requests through sees a GET with an event stream and POSTs to a secret
path; what they carry is sealed by the session's own encryption, so it
sees neither who the user is nor where they go, and the app knows the
server by its key. It has no certificate and comes once in the links.

Each way over TLS (TLS, reality, the CDN's and XHTTP) is in the links three
times: with the handshake sent whole, in pieces, and in tiny pieces over the
name it asks for, against filters that look for the name in one packet. The
app tries them in turn and keeps the one that gets through.
For example:

```sh
curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh |
  sudo sh -s -- -zone t.example.com -reality www.example.org:443 \
    -quic -quic-ports 20000-20100 -quic-obfs -cdn cdn.example.com
```

Every way a server has goes into its links, and the app tries them in their
order. When the way a client is on is cut, what it has open does not end:
the server keeps the client's session for a few minutes, and the client takes
it up again over the same way or another of the server's.

What it puts on the machine is the program in `/usr/local/bin`, the key,
the certificate and the configuration in `/etc/novra-server`, what users
used in `/var/lib/novra-server`, the user `novra-server` and its service (a
systemd unit, or an OpenRC script on Alpine, which writes to
`/var/log/novra-server.log`). It opens no port in any firewall and changes no other service: where
the machine's own resolver has port 53 on loopback, as the one of systemd
does, the server answers on the machine's address and leaves that resolver
alone, and where another server has port 53, the installer says so and
stops; any other port that is taken, it leaves to what has it and takes
another. The service may read its keys and not change them, may write its
configuration back when its users are changed, and the rest of the
machine's files are read-only to it.

The installer is tried in this repository's workflow on Ubuntu 22.04 and
24.04, on x86-64 and ARM: a machine is set up with it, and the real client
connects with the link it printed; its questions are answered through a
terminal. It is also run in containers of Debian 12 and Fedora 41 (with
systemd) and Alpine 3.21 (with OpenRC), from what each lacks to removing it.

## Users

Every user has a key of their own, which their link carries; the server
knows them by it, counts what they move on every way in, and cuts them off
when their quota is used up, their time has run out, or they are turned
off, telling the app why.

```sh
novra-server user add ali -quota 50GB -days 30   # prints ali's link
novra-server user show ali -qr                   # the link again, and its QR code
novra-server user list                           # what each has used
novra-server user set ali -days 30 -reset        # 30 more days, the count from nought
novra-server user set ali -quota 100GB
novra-server user set ali -off                   # and -on
novra-server user set ali -new-key               # the old link stops working
novra-server user set ali -devices 2             # two devices at once at most
novra-server user del ali
```

The link they print is a short one: the same ways in about half the
characters, easier to copy, and to scan as a QR code. Apps before v0.79.0
cannot read it; the management API gives the longer one, which every app
reads (`GET /api/users/NAME/link`, below).

On the server the installer set up, these ask the running server through its
management API, so a change takes effect at once; where the server is not
running they change the file. `-config FILE` names another file. Quotas are
in powers of 1000 (`50GB` is 50,000,000,000 bytes; `50GiB` is in powers of
1024), and count what goes up and down together. `-expires 2027-01-31`
gives an end date (the end of that day, UTC) instead of `-days`, and
`-expires never` takes it away.

`-devices N` lets a user have N devices connected at once (0, the default:
any number). A device names itself to the server when it connects (the app
from core v0.37.0 on; older ones are told apart by their address); one more
is turned away, and the app says why. A device whose connection was lost
still counts for 30 seconds, while it finds another way. `user list` and
`user show` say which devices are connected, over which ways, and from
where.

## The menu

`novra-server`, alone at a terminal (or `novra-server menu`), shows a menu
that does by number what the commands do: users and their links and QR
codes; the ways in, their ports, a new way, one turned off; the routing;
certificates from Let's Encrypt; NovraPanel; and the service: a restart, its
log, an update to the newest release, uninstalling. It is made for a phone's
SSH app, where typing a command line is slow.

## Ways in and their ports

```sh
novra-server ways                    # the ways, numbered, with their ports and how each fares
novra-server ways port 2 8443        # way 2 on port 8443
novra-server ways add ssh            # a new way, on a port that is free
novra-server ways add reality -target www.example.org
novra-server ways add cdn -host cdn.example.com
novra-server ways add xhttp -plain    # plain web requests, without TLS
novra-server ways add xhttp -http3    # over HTTP/2 and HTTP/3 (QUIC, the same port over UDP)
novra-server ways set 2 -http3       # HTTP/3 for a way there is (-no-http3: off)
novra-server ways set 2 -http3-first stun,dns,whole  # what goes first there, each a way of its own
novra-server ways set 7 -no-direct   # the links of DNS way 7 do not say the server's address (-direct: they do)
novra-server ways set 3 -block-after 5 -block-for 600   # SSH way 3: closed to an address for 600 s after 5 wrong passwords (3 and an hour if not said; -1: never)
novra-server ways set 2 -device-connections 16   # a device has 16 connections over way 2 at once, no more (0: any number, as it is unless said)
novra-server ways off 3              # and on, del
novra-server ways check              # fails if a way cannot listen
novra-server ways set 1 -name vpn.example.org -forms whole,sni   # change a way's settings
novra-server ways add webrtc         # a WebRTC way, on UDP 7882 or another that is free
novra-server ways add scrambled      # experimental: TCP scrambled as the QUIC way is, random from the first byte to the last, on a port at random
novra-server ways set 5 -forms whole,uneven   # scrambled way 5 in its second form too: a first packet that does not look random (off unless asked for)
novra-server ways add turn           # a TURN relay, on UDP and TCP 3478, for WebRTC ways
novra-server ways relay 4 add own    # WebRTC way 4 reached through this server's TURN way too
novra-server ways relay 4 add -cloudflare-key ID -cloudflare-token TOKEN   # and through Cloudflare's TURN
novra-server ways set 3 -new-secret  # a new password for an SSH way (a WebRTC way: a new ICE name and password; a scrambled one: a new secret)
novra-server ways address vpn.example.org -ways   # every way reached there
```

`ways address` says where clients reach the machine: better a domain than
an address, for a domain can point to a new address later, and to an IPv6
address as well. With `-ways` every way is reached there (but those
through a CDN, and DNS ways); without it, the ways added from then on.

A WebRTC way can also be reached through TURN relays, each a way of its
own in the links beside the way straight to it: on a network that lets
UDP to the server through, or does not, the relay carries it. A relay is
this server's own TURN way (`ways add turn`, then `ways relay N add own`),
another server's (`ways relay N add -urls turn:other.example:3478?transport=udp,turn:other.example:3478?transport=tcp -secret ITS-SECRET`,
with this server's address in that TURN way's `-peers`), a TURN service by
its URLs and credentials (`-urls ... -username U -credential C`; coturn's
static-auth-secret goes as `-secret`), or Cloudflare's TURN (Realtime, 1,000
GB a month free at the time of writing): a TURN key's id and its API token
(`-cloudflare-key ID -cloudflare-token TOKEN`), with which the server asks
Cloudflare for each user's credentials, lasting as long as the user. A
TURN way relays only to this machine and to the addresses of `-peers`; its
users' credentials are made from its secret, and `-new-secret` changes
them all (give people their links again). Phones hand the relays to their
WebView; other clients use their own TURN client, as Chrome's.

An XHTTP way over TLS can offer HTTP/3 as well (`-http3`): it listens on
its port over UDP too, and tells the browsers that ask over TCP so
(`Alt-Svc`), as a site that offers HTTP/3 does. Links get ways over
HTTP/3 beside the others, one for each thing that goes first: a STUN
request, as a call begins, or a DNS query, for a filter that tells a flow
by its first packets and stops what begins as QUIC; or nothing.
`-http3-first stun,dns,whole` says which (`whole`: nothing); with none
named, STUN and nothing. (Apps on core v0.84.0 know STUN there, on v0.88.0
DNS; older ones leave what they do not know.)
Open the port over UDP as well. Through a CDN, it is the CDN that is reached
over HTTP/3. Apps and NovraPanel call the XHTTP ways by what they speak:
HTTP/2, HTTP/3, and HTTP for the one without TLS.

A DNS way's links say the server's own address too, and apps on core v0.88.0
ask the server itself on port 53, over UDP and, where that does not go
through, TCP, beside the resolvers and in the same connection. The way so
stays where the resolvers are closed, and where port 53 is open it has no
resolver's limits. The apps ask under other sites' names, not under the
tunnel's zone: those that come with Novra, or up to 8 of your own (`"dns"`
under `"cdn"` in the file, or in NovraPanel). Under them the server answers
the tunnel's queries alone, and refuses every other as it refuses all that is
not in its zone. A server that is behind a CDN alone does not give its
address away so, unless you say it: `ways set N -direct`; and `-no-direct`
has none do it.

Through the running server's API, a change takes effect at once: a new way
listens, a moved one moves, one turned off lets its port go, with no
restart. Where the server is not running, the file is changed, and the
server takes it when it starts or is reloaded. A way's port is in the
links, so after a change give people their links again
(`novra-server user show NAME -qr`).

## Routing

The server reaches its users' destinations from its own network unless its
routing says otherwise, as Xray's does: some sites and addresses through a
proxy, a SOCKS5 one such as [LightWarp](https://github.com/iprodev/LightWarp)'s pool of WARP
connections, or an HTTP one; some nowhere; the rest directly.

```sh
novra-server routing outbound add lightwarp -server 127.0.0.1:1080
novra-server routing rule add lightwarp -domain-suffix openai.com,chatgpt.com,geosite:netflix
novra-server routing rule add block -domain-suffix geosite:category-ads-all
novra-server routing rule add lightwarp -ip 1.2.3.0/24 -network udp
novra-server routing show
novra-server routing rule del 3
novra-server routing default direct    # what no rule fits: direct, block or a proxy
```

The first rule that fits decides. A proxy may have several servers (`-server
A:1080,B:1080`), used in turn, a server that does not answer left alone for
half a minute; `-username` and `-password` where it asks for them. SOCKS5
carries UDP too, HTTP does not. Rules by name fit where a client gives an
address too: the server reads the name its TLS or HTTP asks for. The running
server takes a change at once; the routing is in the configuration file
under `"routing"`, and `routing set FILE` takes a whole one in JSON.

Names (`-domain`) are written as Xray writes them, several with commas:

| Name                     | Fits                                                    |
| ------------------------ | ------------------------------------------------------- |
| `full:www.example.com`   | that name alone (a name without a prefix does the same) |
| `domain:example.com`     | it and every name under it, as `-domain-suffix` does    |
| `keyword:example`        | every name that holds the text                          |
| `regexp:^cdn[0-9]+\.`    | every name the expression matches; alone, or the last   |
| `dotless:nas`            | every name with no dot in it that holds the text        |
| `geosite:netflix`        | the names of a list, `geosite:google@ads` a part of it  |
| `ext:iran.dat:other`     | the names of a list file of your own                    |

Addresses (`-ip`) are addresses and prefixes, `geoip:ir` and `ext:FILE:TAG`, and
any of them with `!` before it for every address that is not in it (`!geoip:ir`);
`-list` a country's code or `private`, sites and addresses together; `-port` ports
and ranges; and `-protocol` what the first bytes say: `tls`, `http`, `quic` or
`bittorrent`. A rule for names and for addresses fits either;
`-domain-and-ip` asks for both, as Xray does.

### Who asks, and what a request says

| Option | A rule fits |
| --- | --- |
| `-user ali,regexp:^shop-` | these users, by name or by an expression |
| `-source-ip 1.2.3.0/24` | devices that come from there; written as `-ip` is |
| `-inbound-tag ssh` | what comes by that way in; `ssh:22` for the one on that port |
| `-attr user-agent=curl` | plain HTTP requests with that text, or an expression, in that header; `:method` and `:path` are those of the request |
| `-rule-tag "the shop"` | gives the rule a name: the log says when it fits, once in ten minutes |
| `-webhook URL` | has a POST of JSON sent for each connection it fits, with the keys of Xray's webhook, to an address or a Unix socket (`/run/x.sock:/path`); `-webhook-deduplication 300` once in five minutes for a user, `-webhook-header X-Key=…` with a header |

All a rule asks has to be so. To be told whose torrents were blocked:

```sh
novra-server routing rule del 1
novra-server routing rule add block -protocol bittorrent -at 1 -webhook https://example.com/hook -webhook-deduplication 600
```

### Balancers, and an observatory

A balancer chooses a proxy for each connection, and stands where a proxy does:

```sh
novra-server routing outbound add warp-1 -server 127.0.0.1:1081
novra-server routing outbound add warp-2 -server 127.0.0.1:1082
novra-server routing observatory set -subject-selector warp-
novra-server routing balancer add warp -selector warp- -strategy least_ping -fallback-tag direct
novra-server routing rule add warp -domain geosite:netflix
novra-server routing observatory        # how the proxies do, and which one a balancer takes now
```

`-selector` are proxies, or how their names begin; `direct` may be one.
`-strategy` is `random` (if none is given), `round_robin`, `least_ping` (the one
that answered soonest) or `least_load` (the steadiest; `-expected`, `-max-rtt`,
`-tolerance` and `-baseline` as in Xray). The last two go by what an observatory
sees, which asks for a page through each proxy, one after another
(`-probe-interval`, 10 seconds if not given; `-enable-concurrency` for all at
once), or, with `-burst`, at random times, and goes by the last tries together
(`-interval`, `-sampling`). Where none will do the connection goes to
`-fallback-tag`, or where everything else goes. A proxy that is not reached is
left alone for half a minute, and the connection that found it so goes through
another, after four seconds at most. UDP goes only to proxies that carry it; where
none does it is refused, and a browser goes on over TCP through the same balancer.

### What you have for Xray

`routing set FILE` reads the routing of an Xray configuration as it is, with its
`balancers` and its `observatory` or `burstObservatory`: `outboundTag`,
`balancerTag`, `sourceIP`, `domainStrategy` and the rest mean what they do there.
Proxies are written as Novra has them (`outbounds`: `tag`, `type`, `servers`).
What Novra's server cannot tell (`process`, `sourcePort`, `localIP`,
`vlessRoute`, `script`) is an error that says so. The API and the panel take the
same.

### The rules every server begins with

```
Rules, the first that fits decides:
  1. protocol bittorrent -> block
  2. list private -> block
```

They are rules as any other: they are moved, changed and taken away as those are.

#### Torrents

A provider that is told of what a user shared turns the machine off. So the
first rule blocks BitTorrent, over TCP and over UDP.

```sh
novra-server routing rule del 1                               # torrents go where the other rules say
novra-server routing rule add block -protocol bittorrent -at 1    # blocked again
novra-server routing rule add lightwarp -protocol bittorrent -at 1    # through a proxy
```

With `-ip`, `-domain-suffix`, `-port` or `-network` it is for a part of them
alone, and a rule before it goes before it: with one that sends some addresses
directly, torrents to those go too. A server that is brought up to date from a
version before 0.70 is given the rule once, as its first, unless it has one about
BitTorrent already. What is refused is written in the log, once in ten minutes for
each user, without addresses.

One case gets through: a client that is set to encrypt every connection and
knows its peers from a tracker that is on no list, or by hand. Nothing in what
it sends says what it is.

#### Local addresses and names

The second rule blocks what is not on the internet, the list `private`: the
server's own machine (`127.0.0.0/8`, `::1`), the networks around it
(`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`,
`169.254.0.0/16`, `fc00::/7`, `fe80::/10`), and the names `localhost`, `*.local`
and `*.home.arpa`. The server itself connects to none of those addresses anyway;
with the rule neither a proxy is asked for those names, and what is refused is in the
list of rules.

A server that is brought up to date from a version before 0.72 is given it once,
after the rule about torrents, unless it has one about `private` or
`geoip:private` already. A rule of yours that sends some of it to a proxy, as
`office.local` to one in the office, stays before it. To let users reach the
server's own network, set `"allow_private": true` under `"exit"` in the file and
take the rule out; a server that has that set is not given the rule.

## UDP fragmentation

A UDP datagram that is larger than the line takes (over 1,472 bytes on most)
is sent in fragments. Some providers take fragments of UDP for an attack. With

```sh
novra-server udp-fragmentation never    # allow: as it is unless said
```

none leaves the server, of what its users send or of its own ways, and such a
datagram is not sent at all. It takes hold at once, of open connections too, and
is `"udp_fragmentation": "never"` in the file. Sites, video, calls and games send
smaller datagrams, and so do Novra's own ways.

## Cover sites

Whoever reaches a TLS, CDN or XHTTP way without a user's key (a browser, a
prober) gets a web site. By default it is a page of the server's own, the
same on every server; better, other sites, fetched and shown as the
server's own:

```sh
novra-server cover set https://blog.example https://photos.example
novra-server cover rotate days -days 14   # name: each name keeps one; visit: each visitor, an hour
novra-server cover show                   # and whether each answers
novra-server cover clear
```

A site's addresses in its pages and redirects become the server's; its
HSTS, Alt-Svc, content policy, reporting and cookies are left out, and the
visitor's cookies and address are not passed on. Pages are kept for six
hours, and shown for a week more if the site stops answering. Show only
sites that are yours or that you may show: a famous brand, a bank or a shop
shown on your name can get the name marked as fraud by browsers and the
server suspended by its host. A way's own `decoy` (a web server's
address) comes before the cover. In the file, under `"cover"`; NovraPanel
sets it on each server's page.

## Certificates

```sh
novra-server cert get vpn.example.com -use all     # for the ways in and the API
novra-server cert get 203.0.113.5                  # for the machine's IP address
novra-server cert get vpn.example.com -challenge webroot -webroot /var/www/html
novra-server cert list
```

Let's Encrypt checks the machine on TCP port 80, on a server of
novra-server's own for a moment, through the files of a website that has the
port (`-challenge webroot`), or on port 443 (`-challenge tls`). Certificates
are kept in `/etc/novra-server/certs`, and the running server renews them
when a third of their life is left, keeping their keys, so that the pins in
links stay true; one for an IP address lasts about six days, and is renewed
every few. A certificate another program renews (certbot's in
`/etc/letsencrypt/live`) is named in the file, and the server reads it again
as it changes.

### A certificate browsers trust

By default every way over TLS (`tls`, `xhttp` over TLS, `quic`, and `cdn`
where the CDN reaches it over TLS) has a certificate the server made for
itself, and the links pin its key. That always works, but whoever connects
to the port sees a certificate no authority signed, which no ordinary site
has. A certificate an authority signed makes the way answer like any web
site; the links then carry no pin, and the apps check it as a browser
does. One is needed, too, for a CDN's strict mode.

1. **For a domain name.** Point the name's A record at the server, then
   `novra-server cert get vpn.example.com -use all`. Or in NovraPanel: the
   way, Certificate, Let's Encrypt.
2. **For the IP address, with no domain.** `novra-server cert get
   203.0.113.5 -use tls,xhttp,quic`. Let's Encrypt gives an address a
   certificate of about six days; the server renews it every few days by
   itself. TCP port 80 (or 443) must be reachable from the internet while
   it is asked for, and at each renewal; a plain XHTTP way on port 80
   answers Let's Encrypt itself. For a `tls` way with an address's
   certificate, **leave its name (SNI) empty**: the app then sends no name,
   as a browser sends none to an address, and checks the certificate
   against the address; an IP address cannot be sent as a name.
3. **Your own files**, from any authority (ZeroSSL, for one, gives
   certificates for addresses too): `novra-server cert files cert.pem
   key.pem -use all`, or paste or upload them in NovraPanel. The file has
   the certificate first, then its chain. Give them again when they are
   renewed, or name a file another program renews (certbot's) in the
   configuration. A Cloudflare origin certificate is trusted only by
   Cloudflare: it stays pinned for the apps.
4. **The panel's own certificate.** Where NovraPanel's certificate is for
   the server's name or address too (the same name, or a wildcard),
   the panel gives it to the server's ways, and again each time it renews.
5. **Back to the server's own**: in NovraPanel, or `PUT
   /api/inbounds/N/certificate` with `{"use": "self"}`.

A certificate is checked before it is used, its key and its dates; one
that is not for the way's name or address is used all the same, shown so,
and pinned in the links. A way that does not start with it is put back as
it was. Links made before keep working where the certificate is for what
they check (the way's name, or its address); otherwise send the users
their links again.

## The configuration file

`/etc/novra-server/config.json`, written by `novra-server init` (which the
installer runs) and read by `novra-server run`:

```json
{
  "keyless": false,
  "exit": { "allow_ports": [80, 443] },
  "inbounds": [
    { "type": "tls", "listen": ":443", "address": "203.0.113.5", "name": "example.com" },
    { "type": "dns", "listen": ":53", "zone": "t.example.com", "resolvers": ["8.8.8.8", "1.1.1.1"] }
  ],
  "users": [
    { "name": "ali", "key": "<64 hex digits>", "quota": "50GB", "expires": "2027-01-31" }
  ],
  "api": { "listen": "127.0.0.1:8090", "token": "<random>" }
}
```

- `inbounds` are the ways in, in the order links list them. A TLS way has
  the address clients connect to, the name they ask for, and its
  certificate: `"self"` (the default: one the server made, `tls.crt` and
  `tls.key` beside the file, whose key links carry), `"acme"` (Let's
  Encrypt, for the name), or a file with `certificate_key`. Whoever
  connects without a user's handshake gets the `decoy`: a web server, as
  `host:port`, or else a plain page of the server's own. A DNS way has its
  zone and the resolvers its links name; `record` (`txt`, `aaaa` or `a`)
  and `stealth` shape its links. The server answers in whichever of the
  three each query asks for, whatever `record` says: the app asks each
  resolver in the roomiest type it lets through, unless its user chose
  one. `device_connections` of any way but TURN's is how many connections a
  device may have over it at once, all its sessions' together, from 2 up (any
  number if not given): for a network that stops a server many connections
  go to. Apps are told as they connect (core v0.91.0), and open no more; and
  where there are as many, one that is dead gives its place to the next.
  Wherever it stands in the order, the DNS way is the last resort:
  the app tries it once every other way came to nothing, or after ten seconds
  beside those it is still trying, and while connected makes one ready as soon as
  the other ways are in trouble (core v0.99.0); a session carried by
  another way as well sends its bytes over DNS only while no other way
  answers, from the server as from the app. The server keeps the answers
  of the queries an app sends twice on a lossy line, for the copy that
  comes late: `twin_memory_mb` in all (64 by default) and
  `twin_memory_client_mb` for one app (4), the oldest going first. The
  DNS way of this version speaks only to the app of the same time (core
  v0.71.0 and later): update the server and the app together. On request
  the server sends an app of a known user 64 KiB through a way, at most six
  times an hour: the app's test of whether a kind of way it put behind DNS
  carries again (core v0.72.0); keyless clients, and a seventh request
  within the hour, are refused.
  Each connection an app of a known user makes is filled with 64 KiB before
  it is used, so that one a network stops after its first packets is not
  taken; where a network stopped one soon after that, an app on core v0.85.0
  asks for 128 or 256 KiB (core v0.78.0, and v0.85.0 on the server, for more
  than 64). None of it counts against the user's quota.
- `keyless` lets in clients without a user key: links made before users
  existed. Their traffic is counted as `keyless`.
- `exit` is what is done with each connection (below). Plain DNS that
  comes through the tunnel for 1.1.1.1, 1.0.0.1, 8.8.8.8 or 8.8.4.4 the
  server asks there over HTTPS itself; `"plain_names": true` passes it on
  as it comes.
- `address` is where clients reach the machine, its public address or
  name: the ways added later are reached there. Without it the ways' own
  addresses say it.
- `cdn` is what links give of how the ways through a CDN, and those
  straight to the server over TLS, begin: `names`,
  shown in the place of the server's own; `clean`, addresses of the CDN
  tried first; `ttl`, how many routers a message with another name goes
  through on the way to the CDN (measured by the app if not given, as it
  always is to the server itself); `split`, after how many
  bytes the form of that name cuts, 1 to 4; `record`, how many bytes the
  first of the two `records` has, 1 to 64; `forms`, those used, in their
  order (`whole`, `decoy`, `oob`, `split`, `disorder`, `records`, `ech`,
  `pieces`, `sni`); and `by`, the same for one network alone, by a
  mobile network's code (`432-11`), a provider's number (`AS64500`) or a
  country's code (`IR`), the nearest first. What is left out is what
  comes with the app, and what a user set in their own app goes before
  it.
- `learn` is whether the apps learn how much each network lets a connection
  carry before it stops it without a word, and go on over another before
  that, or over many short ones, over SSH never: `auto` (if not given) or `off`; what a user
  set in their own app goes before it (core v0.91.0).
- `firsts` is what goes ahead of the ways over UDP, QUIC's and XHTTP over
  HTTP/3, for a filter that tells a flow by its first packets, where neither
  a STUN request nor a DNS query gets through: `all`, for every network, and
  `by`, for one alone, by the same codes as in `cdn`, the nearest first. Each
  is a list of up to four beginnings, `{"name", "packets"}`, of one to three
  packets of 1250 bytes at most, written as Xray (noise of type `exp`) and
  AmneziaWG (`I1` to `I5`) write them: `<b 0d0a>` for bytes, `<r 24>` or
  `<r 10-20>` for random ones, `<rc 5>` for letters, `<rd 5>` for digits,
  `<t>` for the time, `<c>` for a counter and `<n>` for 8 random bytes. Every
  such way is in the links once more for it (`own`), the last but DNS; no
  text is in a link: apps have it as they connect, try it by themselves, the
  next beginning after 2 s, and say in their reports by its name whether it
  was answered. Where nothing is written for a network that way is not tried
  there. What a user wrote in their own app goes before it (core v0.98.0).
- `api` is the management API (below); `state` the file where what users
  used is kept (`/var/lib/novra-server/state.json`); `log` is `debug`,
  `info` or `warn`; `key_file` the server's key (`server.key` beside the
  file).

`novra-server reload` (a `SIGHUP`) makes the server read the file
again: users, keyless clients, the exit and the ways in take effect at once;
the key and the API when it is started again. A server may have no way in
when it has the API: the ways are added through it.

## The management API

JSON over HTTP on the address in `api`, the machine's loopback unless you
choose otherwise, with the token as a bearer token
(`Authorization: Bearer <token>`). It is what `novra-server user` uses, and
what a panel can be built on.

| Request | What it does |
|---------|--------------|
| `GET /api/status` | the server's key, its ways in, its totals |
| `GET /api/users` | every user, with what each has used, the devices they may have (`devices`) and those connected (`online`: each with its ways and addresses) |
| `POST /api/users` | add a user: `{"name", "quota", "days" or "expires", "devices", "note", "key"}`; the user comes back with the link. `key`, the user's private key, for the same user on several servers |
| `GET /api/users/NAME` | one user, and the link |
| `PATCH /api/users/NAME` | change a user: `quota`, `expires`, `add_days`, `disabled`, `devices`, `note`, `reset`, `new_key`, `key` |
| `DELETE /api/users/NAME` | remove a user |
| `POST /api/users/batch` | many changes at once, the file written once: `{"add": [users as POST takes them], "change": [{"name", …as PATCH takes it}], "delete": ["NAME", …]}`, at most 20,000; each is made or turned down on its own, and said: `{"results": [{"op", "name", "ok", "error", "user"}]}`. NovraPanel sends its changes this way |
| `GET /api/users/NAME/link` | the link, as every app reads it (409 while the server has no way in) |
| `GET /api/inbounds` | the ways in, numbered from 1, with how each fares: `state` is `serving`, `failed` (with `error`) or `off`; for a way through a CDN, `ech`: for each of its names, whether the CDN takes it encrypted (`on`, `off` or `lookup_failed`); for a DNS way, `direct`: whether links have the apps ask the server itself (`on`), and at which `address`; for an SSH way, `blocking`: whether it is closed to addresses that guess its password (`on`; `after` how many wrong ones, `for` how many seconds), how many connections were turned away in the last 24 hours (`refused`; `since` when they are counted: 24 hours ago, or the server's start if that is later) and to how many addresses it is closed now (`blocked`); no address is said |
| `POST /api/inbounds` | add a way: `{"type", "port", "target", "ssh_user", "host", "clean", "zone", "resolvers", "record", "ports", "obfs", "plain", "http3", "peers", "relays", "settings"}` (`clean`: clean IPs of the CDN of a way through one, which links have apps try before the CDN's name; `settings`: what `PATCH` takes, given at once); on a free port of those usual for its type if no `port`; it serves at once |
| `PATCH /api/inbounds/N` | change way N: `port`, `disabled`, and its settings (`address`, `name`, `host`, `clean`, `path`, `mode`, `target`, `server_names`, `decoy`, `fingerprint`, `forms`, `zone`, `resolvers`, `record`, `stealth`, `direct`, `ports`, `obfs`, `ssh_user`, `banner`, `block_after`, `block_for`, `device_connections` (0: any number), `new_secret`, `http3`, `http3_first`, `peers`, `relays`) |
| `DELETE /api/inbounds/N` | take way N away |
| `PUT /api/inbounds/N/certificate` | way N's certificate: `{"use": "files", "certificate", "key"}` (PEM, the chain after the certificate; kept in `own-certs/`), `{"use": "letsencrypt", "name", "email"}` (the way's name, or the machine's address, when no `name`; up to three minutes), or `{"use": "self"}`; `"all": true` for every way that takes one. The ways come back, each with its `cert`: `source`, `names`, `issuer`, `not_after`, `for` (what the apps check), `fits`, `trusted`, `fingerprint` |
| `PUT /api/inbounds/order` | put the ways in another order: `{"order": [N, …]}`, every way's number once, the first first; the links list the ways in this order, and the apps try them from the first; nothing restarts |
| `PUT /api/address` | where clients reach the machine: `{"address", "ways"}`; `ways` true moves every way there |
| `GET /api/system` | the machine: processors, memory, swap, disk, load, uptime, network (in all and per second), sockets, its addresses, devices online (in all and by kind of way), the server's own process (memory, threads, version, log level, whether it can start again) |
| `GET /api/system/history?window=SECONDS&points=N` | the machine over the last seconds (60 to 86400): every two seconds for an hour or less, else every minute; at most N points (300 by default), each keeping its peaks |
| `GET /api/logs?after=SEQ&limit=N` | the server's last log lines (5,000 at most), those after the line `after`, the level they are kept at, and how large its log files may be (`max_mb`) and are (`file_bytes`); addresses are in them |
| `PUT /api/log` | `{"level": "debug"}` (`info`, `warn`, `error`) and/or `{"max_mb": 50}` (1 to 1000): the log's level, and how many MB `novra-server.log` beside the state and the one before it may hold together (20 by default), at once and in the file |
| `GET /api/limits`, `PUT /api/limits` | `{"streams": 1024, "idle_s": 300}`: how many of its applications' connections a device's connection to the server may have open (more are refused at once), and after how many seconds unused a connection is ended; -1 for no limit |
| `POST /api/restart` | the server stops and systemd starts it again (409 where it is not run by systemd) |
| `GET`, `PUT /api/cdn` | how the ways through a CDN and over TLS begin, as `"cdn"` in the file: `{"names", "clean", "ttl", "split", "record", "forms", "by": {"432-11": {…}}}`; and, as `"dns"`, the names the server is asked itself under on its DNS way (up to 8; those that come with Novra if none). The links have it at once, and so have the apps that are connected, with the server's ways |
| `GET`, `PUT /api/learn` | whether the apps learn how much a network lets a connection carry: `{"learn": "auto"}` or `"off"`, at once and in the file; they are told as they next connect |
| `GET`, `PUT /api/firsts` | what goes ahead of the ways over UDP, as `"firsts"` in the file: `{"all": [{"name": "as dns", "packets": ["<r 2><b 0x8580…>"]}], "by": {"432-11": […]}}`; at once and in the file, and told to the apps as they next connect. What is wrong with a text, in which beginning and packet and at which character, is in the error |
| `GET`, `PUT /api/routing` | the routing, as `"routing"` in the file: `{"rules", "default", "domain_strategy", "lists", "outbounds", "balancers", "observatory", "burst_observatory"}`; Xray's form of it is taken too |
| `POST /api/routing/test` | where a destination goes: `{"destination", "network", "user", "source_ip", "inbound_tag", "protocol", "attrs", "routing"}` (`routing`: one not saved yet) gives `{"outbound", "balancer", "why", "rule", "rule_tag", "addresses"}`; `why` is `rule N` or `default` |
| `GET /api/routing/observatory` | how the proxies do that an observatory tries, and which ones balancers take now: `{"kind", "outbounds", "balancers"}` |
| `POST /api/routing/outbounds/try` | every proxy of the routing tried once, now, whether an observatory watches it or not: `{"outbounds": [{"tag", "alive", "delay_ms", "error"}]}` |
| `GET`, `PUT /api/udp-fragmentation` | whether UDP datagrams larger than the line takes leave the server in fragments: `{"udp_fragmentation": "allow"}`, or `"never"`: such a datagram is not sent; at once, for open connections too, and in the file |
| `POST /api/reload` | read the file again |
| `GET /api/backup` | all that the server would be set up anew from on another machine, as JSON: the configuration without what is the machine's own (`api`, where the state is, how LightWARP is reached), the keys and certificates with the files that are elsewhere, the lists of the routing, what each user has used and when they were last there, and how many LightWARP tunnels there are. Not the log, the machine's history or the reports. Whoever has it has the server: NovraPanel asks for it every hour, and has it in its backups |
| `POST /api/restore` | such a backup, and, on another machine, `"to"`: the address clients reach this one at. All of it is checked first and then put in place, or nothing is (400 says why); the server starts again with it at once (`{"restarting": true}`; 409 where it is not run by systemd). With `to`, what was reached at the address before is at this one and what listened there listens here, while names stay; `moved` says what changed: `{"way", "what", "from", "to", "until"}`. What a user has used only grows by it. At most 32 MB |
| `GET /api/reports?after=` | how the ways did for the apps that connected: each report numbered (`seq`), with its time, user, country, the app's mobile network, the provider of its network (`asn`, `isp`) and every way it tried: whether it connected, what became of it then (`fate`: `healthy`, `choked` by the network, or not known), how long it lived, and the packets and kilobytes each way, and of a QUIC way how often it went on over another of the server's ports (`moves`), how many of those the network had stopped (`stops`) and after how many packets each (`stops_at`); those after the number `after`, or after the time `since` (RFC 3339); the last 5,000 are kept in `reports.json` beside the state file, never the address they came from |
| `PUT /api/shared` | for a user on several servers, what they used on the others and the devices they have there: `{"ttl_s", "users": {"NAME": {"used_elsewhere", "quota", "devices_elsewhere"}}}`; held `ttl_s` seconds (180 if not given), then forgotten. NovraPanel sends it, so that a user's quota and devices count on all their servers together |

A failure is `{"error": "…"}`, with 400, 401, 404 or 409. A change to a way
that cannot start (its port taken, say) is undone, and said so with 409.

To tell which provider a report's network is, the server keeps a list of
networks and their providers, [IPtoASN](https://iptoasn.com/)'s (public
domain), in `isps.tsv.gz` beside the state file: fetched two minutes after
it starts and again every week. The apps are told, by provider, which ways
worked for others there, and try those first. `"isp_list": "off"` in the
state file keeps the server from fetching it; `"isp_list": "https://…"`
fetches it from elsewhere.

### NovraPanel

[NovraPanel](https://github.com/iprodev/NovraPanel) manages the users of
several servers from one web page. For it to reach a server, the API has to
listen where the panel can reach it, over HTTPS:

```sh
sudo novra-server panel -listen 8090
sudo novra-server restart
```

`panel` puts the API on every address, on port 8090, with `"tls": true`
and a certificate the server makes for itself (`api.crt`, `api.key`), and
prints one line, `novra-api://HOST:8090/?pin=…&token=…`, to paste into the
panel. The panel checks the server's certificate by its pin, and the token
lets it change users: keep the line to yourself, and open the port to the
panel's machine alone if you can. Run `novra-server panel` again to see the
line; `novra-server panel -off` puts the API back on the loopback with a new
token. The installer does all of it with `-panel 8090`; with `-bare` too, for
a server the panel sets up from nothing; with `-join`, it also hands the
line to the panel itself.

The installer also sets up a watcher, so that the panel can bring the server
up to date: the server (which runs as its own user) writes the version it is
asked for into `update-request` beside its configuration
(`POST /api/update`); a systemd path unit, `novra-server-update.path`, runs
the installer for that version as root, and the result goes into
`update-result.json` (`GET /api/update`). The panel that manages the users
is noted in the configuration (`panel`); the command line says so before it
changes a user.

## Running it by hand

On a machine without systemd, or to run the server your own way:

```sh
novra-server init -config ./config.json -zone t.example.com -address 203.0.113.5 -user ali -qr
novra-server run -config ./config.json
```

`init` never overwrites a configuration, and keeps a `server.key` it finds
beside it. `novra-server help` prints every command.

**The older way.** A server set up before the configuration file runs with
flags and serves DNS alone, to links without a user key:
`novra-server run -zone t.example.com -key server.key`, with links from
`novra-server link -zone t.example.com -key server.key -resolver 8.8.8.8`
(`-stealth`, `-record aaaa`, `-exit socks5`, `-name` as before). A resolver
in a link can be `192.0.2.1` (UDP), `tcp://192.0.2.1`, `tls://192.0.2.1`,
`tls://dns.example#192.0.2.1`, `https://192.0.2.1/dns-query` or
`https://dns.example/dns-query#192.0.2.1`; one given by name needs its IP
address after `#`, since Novra never looks names up through the system.

dnstt compatibility is gone: `-protocol` is no more, and Novra speaks to
Novra servers alone.

## What the server does with a connection

By default (`"mode": "relay"`) it connects wherever the client asks.
`"allow_ports": [80, 443]` allows only those ports, and addresses on the
server's own network (loopback, private and the like) are refused unless
`"allow_private": true` is set and no rule of the routing
[blocks them](#local-addresses-and-names).

With `"mode": "pipe", "upstream": "HOST:PORT"` every connection goes to one
place instead, a SOCKS5 proxy for example; the links it gives then use the
`socks5` exit.

A download leaves room for the rest, whatever the line: a way has about as
much under way as it carries in a second, by what the app says has come, and
the connections through it write in turn, one that is new or says little
before those that write on and on. Beside downloads on a line that carries 40
KB a second, names, messages and the first byte of a new page come within
seconds; before, they waited behind more than a minute of the download (core
v0.104.0). There is nothing to turn on. At the level `debug` the log says
once a minute what each session carried, over which way, how many connections
are open in it and how much waits (`msg="what the session carried"
way=scrambled:9443 …`).

## BBR

The ways over TCP ask for BBR for their connections where the system lets
the server choose it. Where packets are lost, as on the networks of the
countries that censor, CUBIC, Linux's own, carries a tenth of what BBR does:
through a 20 Mbit/s link that lost 1 % of its packets at 100 ms, a download
over the TLS way carried 0.8 to 1.9 Mbit/s with CUBIC and about 17 with
BBR. The installer loads the module `tcp_bbr` (and at each boot, in
`/etc/modules-load.d/novra-server.conf`) and puts BBR among the congestion
controls a program may choose (`/etc/sysctl.d/90-novra-server.conf`); the
machine's default, and every other program on it, are left as they were.
The server's log says, for each way, which it uses (`congestion=bbr`).
`NOVRA_TCP_CONGESTION=system` in its environment keeps the machine's own.

The way over QUIC sends by a BBR of Novra's own, at both ends, whatever the
system has: there is nothing to turn on (core v0.102.0). The line that says in
the log, at the level `debug`, how such a way ended has how many packets the
server sent, how many in a hundred of them the line lost, and how long an answer
took (`control=bbr "packets sent"=… lost=… "round trip"=…`).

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
