#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Installs novra-server as a service on a Linux machine, under systemd or
# OpenRC (Alpine), with its configuration file and a first user, and says
# what is left to do: the ports to open, the DNS records, and the first
# user's link. As root:
#
#   bash <(curl -Ls https://raw.githubusercontent.com/iprodev/NovraServer/main/install.sh)
#
# At a terminal it asks a few questions, each with an answer in brackets
# that Enter takes: whether the server is set up here or for NovraPanel
# alone, this machine's address, its domain name, the certificate, the ways
# in, the first user, and NovraPanel. Piped into a shell, or with -yes, it
# asks nothing and takes those answers:
#
#   curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh | sudo sh
#
# The ways in are then tls, xhttp, ssh, quic and webrtc, each on a port nothing
# else on the machine has (a website or another server already here is left
# alone), with a first user whose link it prints. -join hands the server to
# a NovraPanel, by the line the panel's Add server gives. What it needs and
# the machine lacks (curl, iproute2, ...) it installs with the machine's own
# package manager. A release other than the latest: its version after the
# command (v0.30.0). Afterwards, novra-server alone opens a menu, and
# novra-server start, stop, log, update, ... do the rest.
#
# Run again, it brings the program to the newest release and keeps the key,
# the configuration and the users. `sh install.sh -help` says the rest.
#
# It changes nothing but its own: the program in /usr/local/bin, its files
# in /etc/novra-server and /var/lib/novra-server, a system user to run as,
# and its service. It opens no port in any firewall and touches no other
# service's settings.
set -euf
LC_ALL=C
export LC_ALL

REPO=https://github.com/iprodev/NovraServer
BIN=/usr/local/bin/novra-server
DIR=/etc/novra-server
KEY=$DIR/server.key
CONFIG=$DIR/config.json
STATE=/var/lib/novra-server
UNIT=/etc/systemd/system/novra-server.service
RC=/etc/init.d/novra-server
LOG=/var/log/novra-server.log
SERVICE=novra-server
RUNAS=novra-server
UPDATER=/usr/local/lib/novra-server/update
WATCHER=/usr/local/lib/novra-server/update-watch
UPDATER_PATH=/etc/systemd/system/novra-server-update.path
UPDATER_SERVICE=/etc/systemd/system/novra-server-update.service
UPDATER_RC=/etc/init.d/novra-server-update
BBR_MODULES=/etc/modules-load.d/novra-server.conf
BBR_SYSCTL=/etc/sysctl.d/90-novra-server.conf
SOCKETS_SYSCTL=/etc/sysctl.d/91-novra-server-sockets.conf
RAW=https://raw.githubusercontent.com/iprodev/NovraServer/main/install.sh

usage() {
	cat << EOF
usage: install.sh [vX.Y.Z] [options]
       install.sh -join ADDRESS
       install.sh -bare [-panel PORT] [-name NAME]
       install.sh -uninstall [-purge]

Installs novra-server as a service (systemd, or OpenRC on Alpine), or
brings an installed one to the newest release (or to vX.Y.Z). The first
time it writes the configuration file, $CONFIG, with ways
in over TLS, XHTTP, SSH and QUIC (each on its usual port, or another that
is free), or the ways the options below name, and a first user, and prints
that user's link. At a terminal, with none of the options that shape it,
it asks first, with an answer that Enter takes; at a terminal on a server
installed before, whether to bring it up to date, set it up again or
remove it. Run again, it keeps the key, the configuration and the users.
Afterwards: novra-server, alone, opens a menu for users, ways in, routing,
certificates, the panel and the service. As root:

  bash <(curl -Ls $RAW)

  -join ADDRESS     hand the server to a NovraPanel: ADDRESS is what the
                    panel's Add server gives (https://…/join/…). The panel
                    then manages its users; no user is made here
  -panel-here       for NovraPanel on this same machine (its installer
                    runs this): no user is made here, the management API
                    stays on the loopback, and the panel is given the
                    server at once
  -advanced         ask, where stdin is not a terminal

  -zone ZONE        a way in over DNS, for the zone ZONE (t.example.com)
  -name NAME        the server's own name (example.com), asked for over TLS;
                    without it, clients reach TLS by this machine's address
  -no-tls           no way in over TLS
  -le               a certificate from Let's Encrypt, for -name (which must
                    point to this machine) or, without it, for this
                    machine's IP address (short-lived, renewed by the
                    server); proven on port 80, or through a website's
                    files with -webroot. Without it the server makes one of
                    its own, and links carry its key. Also on a server
                    installed before
  -webroot DIR      with -le, where port 80 has a website: its directory
  -email ADDRESS    with -le, where Let's Encrypt may write
  -cert-file FILE   your own certificate for the ways over TLS (PEM, with
                    its chain), copied beside the configuration
  -cert-key FILE    with -cert-file, its key
  -acme             a certificate from Let's Encrypt that the TLS way gets
                    for itself on port 443, for -name
  -user NAME        the first user (user1 if not given)
  -resolver ADDR    a resolver for the DNS way's links; may be given more
                    than once (8.8.8.8 and 1.1.1.1 if not given)
  -version vX.Y.Z   the release to install (the latest if not given)
  -from URL         where the release's files are, if not on GitHub
  -binary FILE      install this file instead of fetching a release
  -listen ADDR      the address to answer DNS on (port 53; on the machine's
                    own address if a local resolver has the port on loopback)
  -tls-listen ADDR  the address to answer TLS on (:443, or another port
                    that is free)
  -reality SITE     a way in that looks like the real site SITE
                    (www.example.org, on port 443 if none is given): whoever
                    is not a client meets that site; on port 443, or 8443
                    when TLS has 443
  -cdn NAME         a way in through Cloudflare (or another CDN) for NAME, a
                    name of a domain kept there, proxied, pointing to this
                    machine; the server answers the CDN on port 80
  -quic             a way in over QUIC, on UDP port 443
  -quic-ports A-B   the QUIC way on the UDP ports A to B as well, which
                    clients move between
  -quic-obfs        the QUIC way's packets scrambled with a password, so
                    that they do not look like QUIC
  -xhttp            a way in over HTTP/2, as Xray's XHTTP (TCP port 2053, or
                    another that is free)
  -ssh              a way in that is a real SSH connection to the censor's
                    eyes (TCP port 2222, or another that is free)
  -webrtc           a way in that is a WebRTC data channel, as to a media
                    server (UDP port 7882, or another that is free)
  -lightwarp N      LightWarp beside the server (github.com/iprodev/LightWarp):
                    N tunnels to Cloudflare WARP, served on 127.0.0.1:40000,
                    for the routing to send the sites that refuse this
                    machine's address to; also on a server installed before
                    (systemd only)
  -yes              ask nothing, at a terminal too
  -panel PORT       let NovraPanel manage this server: its management API
                    over HTTPS on TCP port PORT (8090, say), and a line to
                    paste into the panel, printed at the end; also on a
                    server installed before
  -bare             the server alone, for NovraPanel to set up: no way in
                    and no user, its management API over HTTPS on the port
                    of -panel (8090 if not given); the ways and the users
                    are added in the panel, and serve at once. -name, if
                    given, is where clients will reach it (its address if
                    not)
  -- ARGUMENTS      more for \`novra-server init\`, for example
                    -allow-ports 80,443

What shapes the configuration is used the first time only; after that,
change users with \`novra-server user\` and the rest in $CONFIG.

NOVRA_ADDRESS, if set, is this machine's address as the world reaches it
(found by itself if not).

  -uninstall        remove the service and the program; the key, the
                    configuration and what users used stay
  -purge            with -uninstall: remove those and the user as well

$REPO
EOF
}

say() { printf '%s\n' "$*"; }

fail() {
	printf 'install: %s\n' "$*" >&2
	exit 1
}

warn() { printf '%s%s%s\n' "${yellow:-}" "$*" "${off:-}"; }

# paint sets the colours, where what is said goes to a terminal.
paint() {
	green='' yellow='' blue='' bold='' off=''
	if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-dumb}" != dumb ]; then
		esc=$(printf '\033')
		green="${esc}[32m" yellow="${esc}[33m" blue="${esc}[36m" bold="${esc}[1m" off="${esc}[0m"
	fi
}

# private says whether an IPv4 address is of a private network, which the
# world does not reach.
private() {
	case "$1" in
	10.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].* | 127.* | 169.254.* | \
		100.6[4-9].* | 100.[7-9][0-9].* | 100.1[01][0-9].* | 100.12[0-7].*) return 0 ;;
	esac
	return 1
}

# ipaddr says whether $1 is an IPv4 address.
ipaddr() {
	case "$1" in
	'' | *[!0-9.]* | .* | *. | *..*) return 1 ;;
	esac
	(
		IFS=.
		# shellcheck disable=SC2086 # split at the dots, on purpose
		set -- $1
		[ $# = 4 ] || exit 1
		for octet in "$@"; do
			[ "${#octet}" -le 3 ] && [ "$octet" -le 255 ] || exit 1
		done
	)
}

# find_address sets $address to where the world reaches this machine:
# NOVRA_ADDRESS if it is set; else the machine's own address on its way
# out, unless that is a private one (a cloud's network, behind its NAT);
# then what a service outside sees; else the machine's own after all.
find_address() {
	own=$(ip -4 route get 1.1.1.1 2> /dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n 1)
	address=${NOVRA_ADDRESS:-}
	if [ -n "$address" ]; then
		plain NOVRA_ADDRESS "$address"
		return
	fi
	if [ -n "$own" ] && ! private "$own"; then
		address=$own
		return
	fi
	for url in https://api4.ipify.org https://ipv4.icanhazip.com https://v4.ident.me https://ipv4.myexternalip.com/raw; do
		seen=$( (curl -4 -fsS --max-time 4 "$url" || wget -qO- -T 4 "$url") 2> /dev/null | tr -d ' \r\n') || seen=
		if ipaddr "$seen"; then
			address=$seen
			return
		fi
	done
	address=$own
}

# machine looks at the machine once: Linux, root, and its service manager,
# which it sets $init to.
machine() {
	[ -z "${init:-}" ] || return 0
	[ "$(uname -s)" = Linux ] || fail "this installs on Linux; elsewhere, take the program from $REPO/releases and run it yourself"
	[ "$(id -u)" = 0 ] || fail "run it as root: sudo -i, and then the same command again"
	if command -v systemctl > /dev/null 2>&1 && [ -d /run/systemd/system ]; then
		init=systemd
	elif command -v openrc-run > /dev/null 2>&1 && command -v rc-service > /dev/null 2>&1; then
		init=openrc
	else
		fail "this machine runs neither systemd nor OpenRC; take the program from $REPO/releases and start it the way this system starts its services"
	fi
}

# ready makes the place to work in, once, and installs what is needed and
# not here.
ready() {
	[ -z "${work:-}" ] || return 0
	work=$(mktemp -d)
	trap 'rm -rf "$work" "$BIN.new"' EXIT
	prerequisites
}

# prerequisites installs what this installer and the program need and the
# machine lacks, with the machine's own package manager: ss and ip, curl,
# the authorities' certificates, useradd.
prerequisites() {
	wanted=
	if ! command -v ss > /dev/null 2>&1 || ! command -v ip > /dev/null 2>&1; then wanted="$wanted iproute"; fi
	if ! command -v curl > /dev/null 2>&1 && ! command -v wget > /dev/null 2>&1; then wanted="$wanted curl"; fi
	cas=
	for f in /etc/ssl/certs/ca-certificates.crt /etc/pki/tls/certs/ca-bundle.crt /etc/ssl/ca-bundle.pem /etc/ssl/cert.pem; do
		[ ! -s "$f" ] || cas=yes
	done
	[ -n "$cas" ] || wanted="$wanted cas"
	command -v useradd > /dev/null 2>&1 || wanted="$wanted useradd"
	[ -n "$wanted" ] || return 0
	if command -v apt-get > /dev/null 2>&1; then
		pm=apt
	elif command -v dnf > /dev/null 2>&1; then
		pm=dnf
	elif command -v yum > /dev/null 2>&1; then
		pm=yum
	elif command -v pacman > /dev/null 2>&1; then
		pm=pacman
	elif command -v zypper > /dev/null 2>&1; then
		pm=zypper
	elif command -v apk > /dev/null 2>&1; then
		pm=apk
	else
		fail "this machine lacks$wanted, and no package manager known here (apt, dnf, yum, pacman, zypper, apk) can install it"
	fi
	packages=
	for want in $wanted; do
		case "$pm:$want" in
		dnf:iproute | yum:iproute) packages="$packages iproute" ;;
		*:iproute) packages="$packages iproute2" ;;
		*:curl) packages="$packages curl" ;;
		*:cas) packages="$packages ca-certificates" ;;
		apt:useradd) packages="$packages passwd" ;;
		dnf:useradd | yum:useradd) packages="$packages shadow-utils" ;;
		*:useradd) packages="$packages shadow" ;;
		esac
	done
	say "Installing what is needed and not here:$packages"
	# shellcheck disable=SC2086 # the packages are several arguments
	case "$pm" in
	apt) { DEBIAN_FRONTEND=noninteractive apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q $packages; } > "$work/packages" 2>&1 ;;
	dnf) dnf install -y -q $packages > "$work/packages" 2>&1 ;;
	yum) yum install -y -q $packages > "$work/packages" 2>&1 ;;
	pacman) pacman -Sy --noconfirm --needed $packages > "$work/packages" 2>&1 ;;
	zypper) zypper --non-interactive -q install $packages > "$work/packages" 2>&1 ;;
	apk) apk add --no-cache -q $packages > "$work/packages" 2>&1 ;;
	esac || {
		tail -n 5 "$work/packages" >&2
		fail "these could not be installed:$packages; install them, and run this again"
	}
}

# The service, under systemd or OpenRC.
svc_running() {
	if [ "$init" = systemd ]; then
		systemctl is-active --quiet "$SERVICE" 2> /dev/null
	else
		rc-service "$SERVICE" status > /dev/null 2>&1
	fi
}

svc_restart() {
	if [ "$init" = systemd ]; then
		systemctl reset-failed "$SERVICE" > /dev/null 2>&1 || true
		systemctl restart "$SERVICE" || true
	else
		rc-service "$SERVICE" restart > /dev/null 2>&1 || true
	fi
}

# svc_steady says whether the service runs, a moment after it was started,
# and was not started again in the while.
svc_steady() {
	if [ "$init" = systemd ]; then
		sleep 3
		restarts=$(systemctl show -p NRestarts "$SERVICE" 2> /dev/null | sed 's/.*=//')
		systemctl is-active --quiet "$SERVICE" && [ "${restarts:-0}" = 0 ]
	else
		sleep 1
		pid_one=$(pgrep -f "^$BIN run" | head -n 1) || pid_one=
		sleep 2
		pid_two=$(pgrep -f "^$BIN run" | head -n 1) || pid_two=
		[ -n "$pid_one" ] && [ "$pid_one" = "$pid_two" ] && rc-service "$SERVICE" status > /dev/null 2>&1
	fi
}

svc_log() {
	if [ "$init" = systemd ]; then
		journalctl -u "$SERVICE" -n 20 --no-pager >&2 || true
	else
		tail -n 20 "$LOG" >&2 2> /dev/null || true
	fi
}

svc_off() {
	if [ "$init" = systemd ]; then
		systemctl disable --now "$SERVICE" > /dev/null 2>&1 || true
	else
		rc-service "$SERVICE" stop > /dev/null 2>&1 || true
		rc-update del "$SERVICE" default > /dev/null 2>&1 || true
	fi
}

# What goes onto a command line is kept to what can be read as nothing but
# plain words: no quotes, no dollar or percent sign, nothing a shell or
# systemd would expand.
plain() {
	case "$2" in
	*[!]A-Za-z0-9_.,:/#[-]*) fail "$1 may hold only letters, digits and _ . , : / # [ ] -, and this does not: $2" ;;
	esac
}

fetch() {
	if command -v curl > /dev/null 2>&1; then
		curl -fsSL --retry 3 -o "$2" "$1"
	elif command -v wget > /dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		fail "curl or wget is needed to fetch the program"
	fi
}

uninstall() {
	if [ "$init" = systemd ]; then
		systemctl disable --now "$SERVICE" "$SERVICE-update.path" > /dev/null 2>&1 || true
	else
		for s in "$SERVICE" "$SERVICE-update"; do
			rc-service "$s" stop > /dev/null 2>&1 || true
			rc-update del "$s" default > /dev/null 2>&1 || true
		done
	fi
	rm -f "$UNIT" "$RC" "$BIN" "$BIN.new" "$UPDATER" "$WATCHER" "$UPDATER_PATH" "$UPDATER_SERVICE" "$UPDATER_RC" "$DIR/updater" "$DIR/update-request" "$BBR_MODULES" "$BBR_SYSCTL" "$SOCKETS_SYSCTL"
	if [ "$init" = systemd ]; then
		systemctl daemon-reload
		systemctl reset-failed "$SERVICE" > /dev/null 2>&1 || true
	fi
	if [ -z "$1" ]; then
		say "novra-server is removed. Its key, its configuration and what its users used are still in $DIR and $STATE; -uninstall -purge removes those too."
		return
	fi
	rm -rf "$DIR" "$STATE" "$LOG"
	# The user is removed if it is the one made here.
	if [ "$(getent passwd "$RUNAS" | cut -d: -f6)" = /nonexistent ]; then
		userdel "$RUNAS" > /dev/null 2>&1 || true
	fi
	say "novra-server is removed, with its key, its configuration and its user."
}

# BBR for the server's ways over TCP, which ask for it: where packets are
# lost, as on the networks of the countries that censor, CUBIC, Linux's
# own, carries a tenth of what BBR does. The module is loaded, now and at
# each boot, and BBR put among the congestion controls a program may choose
# for its own connections; the machine's default is left as it is, and so
# is everything else that runs on it.
bbr() {
	available=/proc/sys/net/ipv4/tcp_available_congestion_control
	allowed=/proc/sys/net/ipv4/tcp_allowed_congestion_control
	grep -qw bbr "$available" 2> /dev/null || modprobe tcp_bbr > /dev/null 2>&1 || true
	if ! grep -qw bbr "$available" 2> /dev/null; then
		say "This machine's kernel has no BBR: the server's ways use its own congestion control, and carry less where packets are lost."
		return
	fi
	mkdir -p "${BBR_MODULES%/*}" && echo tcp_bbr > "$BBR_MODULES" 2> /dev/null || true
	if ! grep -qw bbr "$allowed" 2> /dev/null; then
		list="$(cat "$allowed") bbr"
		if sysctl -q -w "net.ipv4.tcp_allowed_congestion_control=$list" > /dev/null 2>&1 ||
			{ printf '%s\n' "$list" > "$allowed"; } 2> /dev/null; then
			mkdir -p "${BBR_SYSCTL%/*}" &&
				printf '# novra-server: its ways may choose BBR. Written by its installer.\nnet.ipv4.tcp_allowed_congestion_control = %s\n' "$list" > "$BBR_SYSCTL" 2> /dev/null || true
		else
			say "BBR could not be made available to the server here: its ways use the machine's own congestion control."
			return
		fi
	fi
	say "Its ways over TCP use BBR, which carries far more where packets are lost; the machine's other programs are left as they were."
}

# Room for many users' connections: each of their applications' connections
# is a socket of the server's towards its destination. Each setting is made
# only more generous than the machine has it, never less, and kept in a file
# of its own, which removing the server removes.
sockets() {
	# lines are what was set, each ended with ";".
	lines=""
	# more() sets name to want where the machine has less, and notes it.
	more() {
		name=$1
		want=$2
		file=/proc/sys/$(printf '%s' "$name" | tr . /)
		[ -r "$file" ] || return 0
		have=$(awk '{print $1}' "$file" 2> /dev/null)
		case $have in '' | *[!0-9]*) return 0 ;; esac
		[ "$have" -ge "$want" ] && return 0
		if sysctl -q -w "$name=$want" > /dev/null 2>&1; then
			lines="$lines$name = $want;"
		fi
	}
	# less() sets name to want where the machine has more: the lower end
	# of the ports for outgoing connections, so that there are more.
	less() {
		name=$1
		want=$2
		file=/proc/sys/$(printf '%s' "$name" | tr . /)
		[ -r "$file" ] || return 0
		low=$(awk '{print $1}' "$file" 2> /dev/null)
		high=$(awk '{print $2}' "$file" 2> /dev/null)
		case $low$high in '' | *[!0-9]*) return 0 ;; esac
		[ "$low" -le "$want" ] && return 0
		if sysctl -q -w "$name=$want $high" > /dev/null 2>&1; then
			lines="$lines$name = $want $high;"
		fi
	}
	more net.core.somaxconn 4096
	more net.ipv4.tcp_max_syn_backlog 8192
	more net.netfilter.nf_conntrack_max 262144
	more fs.file-max 1048576
	less net.ipv4.ip_local_port_range 10240
	# Connections the server ended wait less before their ports are used
	# again (the kernel's own 60 s).
	fin=/proc/sys/net/ipv4/tcp_fin_timeout
	if [ -r "$fin" ] && [ "$(cat "$fin")" -gt 15 ] 2> /dev/null && sysctl -q -w net.ipv4.tcp_fin_timeout=15 > /dev/null 2>&1; then
		lines="${lines}net.ipv4.tcp_fin_timeout = 15;"
	fi
	if [ -n "$lines" ]; then
		mkdir -p "${SOCKETS_SYSCTL%/*}" &&
			{
				printf '# novra-server: room for many connections. Written by its installer.\n'
				printf '%s' "$lines" | tr ';' '\n'
			} > "$SOCKETS_SYSCTL" 2> /dev/null || true
	fi
}

# The sockets that listen on a port (u: UDP, t: TCP), without the server's
# own: one address a line.
listening() {
	ss -H -l"$1"np "sport = :$2" 2> /dev/null | grep -v '"novra-server"' |
		awk -v port=":$2" '{ for (i = 1; i <= NF; i++) if (substr($i, length($i) - length(port) + 1) == port) { print $i; break } }'
}

# freeport PROTO PORT... sets $port to the first of the ports that nothing
# on this machine listens on, for t(cp) or u(dp), and no way was given yet;
# or to one at random from 20000 to 59999.
freeport() {
	proto=$1
	shift
	for p in "$@"; do
		case "$taken" in *" $proto/$p "*) continue ;; esac
		if [ -z "$(listening "$proto" "$p")" ]; then
			taken="$taken$proto/$p "
			port=$p
			return
		fi
	done
	tries=0
	while [ $tries -lt 200 ]; do
		p=$(($(od -An -N2 -tu2 /dev/urandom | tr -d ' ') % 40000 + 20000))
		case "$taken" in *" $proto/$p "*) ;; *)
			if [ -z "$(listening "$proto" "$p")" ]; then
				taken="$taken$proto/$p "
				port=$p
				return
			fi
			;;
		esac
		tries=$((tries + 1))
	done
	fail "no free port was found on this machine"
}

# Who has a port, for saying why another was chosen.
holder() {
	ss -H -l"$1"np "sport = :$2" 2> /dev/null | sed -n 's/.*users:(("\([^"]*\)".*/\1/p' | head -n 1
}

# taken_note WAY WANTED GOT PROTO says the port a way wanted was taken, and
# which it has instead.
taken_note() {
	if [ "$3" != "$2" ] && [ -n "$(listening "$4" "$2")" ]; then
		who=$(holder "$4" "$2")
		kind=TCP
		[ "$4" = t ] || kind=UDP
		say "$kind port $2 is taken here${who:+ (by $who)}: $1 answers on port $3 instead."
	fi
}

# ask QUESTION DEFAULT reads an answer from the terminal into $answer.
ask() {
	if [ -n "$2" ]; then
		printf '%s%s%s [%s]: ' "$bold" "$1" "$off" "$2" > /dev/tty
	else
		printf '%s%s%s: ' "$bold" "$1" "$off" > /dev/tty
	fi
	answer=
	IFS= read -r answer < /dev/tty || answer=
	[ -n "$answer" ] || answer=$2
}

# agree QUESTION DEFAULT asks for yes or no; it is true for yes.
agree() {
	while :; do
		ask "$1 (y/n)" "$2"
		case "$answer" in
		y | Y | yes | Yes | YES) return 0 ;;
		n | N | no | No | NO) return 1 ;;
		esac
		say "y or n, please."
	done
}

# lightwarp_setup installs LightWarp (github.com/iprodev/LightWarp) beside
# the server with $1 tunnels to Cloudflare WARP, served as SOCKS5 on
# 127.0.0.1:40000 for the routing; or sets the number on one installed.
lightwarp_setup() {
	if [ "$init" != systemd ] || ! command -v bash > /dev/null 2>&1; then
		warn "LightWarp needs bash and systemd: it was not installed."
		return 0
	fi
	ready
	say "Installing LightWarp with $1 tunnels…"
	if fetch https://raw.githubusercontent.com/iprodev/LightWarp/main/install.sh "$work/lightwarp.sh" &&
		bash "$work/lightwarp.sh" --count "$1" < /dev/null > "$work/lightwarp.log" 2>&1 &&
		/usr/local/bin/lightwarp config set -c /etc/lightwarp/config.yaml "count=$1" >> "$work/lightwarp.log" 2>&1 &&
		systemctl restart lightwarp >> "$work/lightwarp.log" 2>&1; then
		say "LightWarp serves its pool on 127.0.0.1:40000: send sites to it in the routing (outbound lightwarp)."
	else
		warn "LightWarp could not be installed:"
		tail -n 5 "$work/lightwarp.log" 2> /dev/null | sed 's/^/  /'
	fi
}

# updater sets up what lets a panel bring the server up to date: the
# server, which runs as its own user, writes the version it is asked for
# into $DIR/update-request; a path unit sees it and has root run this
# installer for that version, and the server writes how it went beside its
# configuration, for the panel to read.
updater() {
	install -d -m 0755 "${UPDATER%/*}"
	cat > "$UPDATER.new" << 'EOF'
#!/bin/sh
# Brings novra-server to the version its panel asked for, as root: written
# by its installer, run by novra-server-update.service.
set -u
DIR=/etc/novra-server
request=$DIR/update-request
[ -e "$request" ] || exit 0
wanted=$(head -n 1 "$request" | tr -d ' \r\n')
rm -f "$request"
case "$wanted" in
lightwarp:*)
	# LightWarp beside the server, as the panel asked: N tunnels, or
	# removed.
	n=${wanted#lightwarp:}
	case "$n" in
	remove) set -- --uninstall ;;
	'' | *[!0-9]*) exit 0 ;;
	*) set -- --count "$n" ;;
	esac
	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	url=https://raw.githubusercontent.com/iprodev/LightWarp/main/install.sh
	ok=
	if ! command -v bash > /dev/null 2>&1 || ! command -v systemctl > /dev/null 2>&1; then
		echo "LightWarp needs bash and systemd" > "$work/log"
	elif { curl -fsSL "$url" -o "$work/install.sh" || wget -qO "$work/install.sh" "$url"; } > "$work/log" 2>&1; then
		if bash "$work/install.sh" "$@" < /dev/null > "$work/log" 2>&1; then
			ok=-ok
			# Its installer keeps the number in a configuration it finds.
			if [ "$n" != remove ] && [ -x /usr/local/bin/lightwarp ]; then
				{ /usr/local/bin/lightwarp config set -c /etc/lightwarp/config.yaml "count=$n" &&
					systemctl restart lightwarp; } >> "$work/log" 2>&1 || ok=
			fi
		fi
	else
		echo "the installer could not be fetched from $url" >> "$work/log"
	fi
	now=$(/usr/local/bin/lightwarp version 2> /dev/null | head -n 1 | tr -cd 'A-Za-z0-9 ._()+-')
	# shellcheck disable=SC2086 # $ok is an option, or nothing
	/usr/local/bin/novra-server update-done -config "$DIR/config.json" -what lightwarp $ok -version "${now:-}" -log "$work/log" 2> /dev/null
	exit 0
	;;
latest) url=https://github.com/iprodev/NovraServer/releases/latest/download/install.sh ;;
v[0-9]*.[0-9]*.[0-9]*)
	case "$wanted" in *[!v0-9.]*) exit 0 ;; esac
	url=https://github.com/iprodev/NovraServer/releases/download/$wanted/install.sh
	;;
*) exit 0 ;;
esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
ok=
if { curl -fsSL "$url" -o "$work/install.sh" || wget -qO "$work/install.sh" "$url"; } > "$work/log" 2>&1; then
	if [ "$wanted" = latest ]; then
		sh "$work/install.sh" -yes < /dev/null > "$work/log" 2>&1 && ok=-ok
	else
		sh "$work/install.sh" -yes -version "$wanted" < /dev/null > "$work/log" 2>&1 && ok=-ok
	fi
else
	echo "the installer could not be fetched from $url" >> "$work/log"
fi
now=$(/usr/local/bin/novra-server version 2> /dev/null | cut -d' ' -f2)
# shellcheck disable=SC2086 # $ok is an option, or nothing
/usr/local/bin/novra-server update-done -config "$DIR/config.json" $ok -version "${now:-}" -log "$work/log" 2> /dev/null || {
	# A release older than this can say only whether it went.
	if [ -n "$ok" ]; then went=true; else went=false; fi
	printf '{"at": "%s", "ok": %s, "version": "%s"}\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$went" "${now:-}" > "$DIR/update-result.json"
}
EOF
	chmod 0755 "$UPDATER.new"
	mv -f "$UPDATER.new" "$UPDATER"
	if [ "$init" = systemd ]; then
		cat > "$UPDATER_PATH" << EOF
[Unit]
Description=Bring novra-server up to date when its panel asks

[Path]
PathExists=$DIR/update-request

[Install]
WantedBy=multi-user.target
EOF
		cat > "$UPDATER_SERVICE" << EOF
[Unit]
Description=Bring novra-server up to date
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=$UPDATER
TimeoutStartSec=15min
EOF
	else
		cat > "$WATCHER.new" << EOF
#!/bin/sh
# Waits for novra-server's panel to ask for an update: written by its
# installer, run by the service novra-server-update.
while :; do
	[ ! -e $DIR/update-request ] || $UPDATER
	sleep 5
done
EOF
		chmod 0755 "$WATCHER.new"
		mv -f "$WATCHER.new" "$WATCHER"
		cat > "$UPDATER_RC" << EOF
#!/sbin/openrc-run
# Brings novra-server up to date when its panel asks: written by its
# installer.
name="novra-server-update"
description="Bring novra-server up to date when its panel asks"
command="$WATCHER"
supervisor="supervise-daemon"

depend() {
	need net
}
EOF
		chmod 0755 "$UPDATER_RC"
	fi
	# What the helper does beside updates, for the server to read.
	echo lightwarp > "$DIR/updater"
	chmod 0644 "$DIR/updater"
}

main() {
	paint
	# taken holds the ports chosen so far, " t/443 u/443 ", so that two
	# ways are not given the same one.
	taken=" "
	zone=
	name=
	tls=yes
	acme=
	first=user1
	version=
	from=
	binary=
	listen=
	tlslisten=
	reality=
	cdn=
	quic=
	quicports=
	quicobfs=
	panel=
	xhttp=
	ssh=
	webrtc=
	le=
	webroot=
	email=
	yes=
	resolvers=
	extra=
	removing=
	purging=
	bare=
	userset=
	advanced=
	join=
	here=
	ownfile=
	ownkey=
	lightwarp=

	while [ $# -gt 0 ]; do
		case "$1" in
		-zone | -name | -user | -version | -from | -binary | -listen | -tls-listen | -resolver | -reality | -cdn | -quic-ports | -panel | -webroot | -email | -join | -cert-file | -cert-key | -lightwarp)
			[ $# -ge 2 ] || fail "$1 needs a value"
			case "$1" in
			-zone) zone=$2 ;;
			-name) name=$2 ;;
			-user)
				first=$2
				userset=yes
				;;
			-version) version=$2 ;;
			-from) from=${2%/} ;;
			-binary) binary=$2 ;;
			-listen) listen=$2 ;;
			-tls-listen) tlslisten=$2 ;;
			-reality) reality=$2 ;;
			-cdn) cdn=$2 ;;
			-panel) panel=$2 ;;
			-webroot) webroot=$2 ;;
			-email) email=$2 ;;
			-join) join=$2 ;;
			-cert-file) ownfile=$2 ;;
			-cert-key) ownkey=$2 ;;
			-lightwarp)
				case "$2" in '' | *[!0-9]*) fail "-lightwarp needs a number of tunnels" ;; esac
				[ "$2" -ge 1 ] && [ "$2" -le 64 ] || fail "-lightwarp: 1 to 64 tunnels"
				lightwarp=$2
				;;
			-quic-ports)
				quic=yes
				quicports=$2
				;;
			-resolver)
				plain "a resolver" "$2"
				resolvers="$resolvers -resolver $2"
				;;
			esac
			shift 2
			;;
		v[0-9]*)
			version=$1
			shift
			;;
		-no-tls)
			tls=
			shift
			;;
		-acme)
			acme=yes
			shift
			;;
		-le)
			le=yes
			shift
			;;
		-xhttp)
			xhttp=yes
			shift
			;;
		-ssh)
			ssh=yes
			shift
			;;
		-webrtc)
			webrtc=yes
			shift
			;;
		-yes)
			yes=yes
			shift
			;;
		-advanced)
			advanced=yes
			shift
			;;
		-panel-here)
			here=yes
			shift
			;;
		-bare)
			bare=yes
			shift
			;;
		-quic)
			quic=yes
			shift
			;;
		-quic-obfs)
			quic=yes
			quicobfs=yes
			shift
			;;
		-uninstall)
			removing=yes
			shift
			;;
		-purge)
			purging=yes
			shift
			;;
		--)
			shift
			for word in "$@"; do
				plain "what follows --" "$word"
				case "$word" in
				-protocol) fail "-protocol is no more: a Novra server speaks Novra's own protocol alone" ;;
				esac
				extra="$extra $word"
			done
			break
			;;
		-h | -help | --help)
			usage
			exit 0
			;;
		*) fail "there is no option $1 (-help lists them)" ;;
		esac
	done
	# At a terminal (or with -advanced), as root, with nothing said that
	# shapes the server: questions, each with an answer that Enter takes.
	asking=
	if [ -z "$removing$yes" ] && { [ -t 0 ] || [ -n "$advanced" ]; } && [ "$(id -u)" = 0 ] && [ "$(uname -s)" = Linux ] &&
		[ -z "$zone$name$acme$le$listen$tlslisten$reality$cdn$quic$xhttp$ssh$webrtc$panel$extra$bare$join$here$ownfile$ownkey" ] && [ -n "$tls" ] &&
		(: < /dev/tty) 2> /dev/null; then
		asking=yes
	fi
	# Where a server is installed already: whether to bring it up to date,
	# set it up again from the start, or remove it.
	again=
	if [ -n "$asking" ] && [ -e "$CONFIG" ]; then
		machine
		installed=$("$BIN" version 2> /dev/null) || installed="a program that does not run here"
		state=stopped
		if svc_running; then state=running; fi
		say "novra-server is installed here: $installed, $state."
		say "  1. bring it up to date: the newest release, its configuration, users and links as they are"
		say "  2. set it up again from the start, with the questions of a first install;"
		say "     the users' links stop working (what is there now is kept beside it)"
		say "  3. remove it; its key, configuration and users stay in $DIR"
		say "  4. remove it with everything"
		ask "Which" 1
		case "$answer" in
		1) ;;
		2) again=yes ;;
		3) removing=yes ;;
		4) removing=yes purging=yes ;;
		*) fail "there is no choice $answer" ;;
		esac
		say
	fi
	# The first time, or set up again: what the server needs is asked.
	lename=
	if [ -n "$asking" ] && [ -z "$removing" ] && { [ ! -e "$CONFIG" ] || [ -n "$again" ]; }; then
		machine
		ready
		find_address
		say
		say "${green}Installing novra-server.$off A few questions; Enter takes what is in [brackets]."
		say
		say "  1. set it up here: its ways in and a first user"
		say "  2. for NovraPanel alone: no way in and no user yet; they are added in the panel"
		while :; do
			ask "Which" 1
			case "$answer" in
			1) break ;;
			2)
				bare=yes
				break
				;;
			*) say "1 or 2, please." ;;
			esac
		done
		while :; do
			ask "This machine's address, as the world reaches it" "$address"
			if ipaddr "$answer"; then
				address=$answer
				break
			fi
			say "An IPv4 address, please (203.0.113.5)."
		done
		if [ -n "$bare" ]; then
			ask "Where clients will reach this machine: its domain name, or its address" "$address"
			[ "$answer" = "$address" ] || name=$answer
			freeport t 8090 8091 8092 9090 9091
			ask "The port of the API, for the panel" "$port"
			panel=$answer
			taken=" "
		else
			ask "The server's domain name, if one points to this machine (none: its address)" ""
			name=$answer
			plain "the name" "$name"
			say
			say "${bold}The certificate of the ways over TLS:$off"
			say "  1. Let's Encrypt, for a domain name (it must point to this machine)"
			say "  2. Let's Encrypt, for this machine's IP address (renewed every few days)"
			say "  3. Your own certificate files"
			say "  4. Its own (links carry its key; nothing to renew)"
			say "  ${blue}1 and 2 need TCP port 80 open to the world, for Let's Encrypt to check.$off"
			while :; do
				ask "Choose" 4
				case "$answer" in
				1)
					if [ -z "$name" ]; then
						ask "The domain name, pointing to this machine" ""
						[ -n "$answer" ] || continue
						name=$answer
						plain "the name" "$name"
					fi
					le=yes
					break
					;;
				2)
					if private "$address"; then
						say "Let's Encrypt cannot reach $address, an address of a private network; another, please."
						continue
					fi
					le=yes lename=$address
					break
					;;
				3)
					ask "The certificate's file, with its chain (PEM)" ""
					[ -f "$answer" ] || { say "There is no file ${answer:-by that name}."; continue; }
					ownfile=$answer
					ask "Its key's file" ""
					[ -f "$answer" ] || { say "There is no file ${answer:-by that name}."; ownfile=; continue; }
					ownkey=$answer
					break
					;;
				4) break ;;
				*) say "1, 2, 3 or 4, please." ;;
				esac
			done
			if [ -n "$le" ] && [ -n "$(ss -H -ltn 'sport = :80' 2> /dev/null)" ]; then
				ask "Port 80 has a website here; its directory, for Let's Encrypt's check" /var/www/html
				webroot=$answer
			fi
			say
			say "Ways in: tls, xhttp (HTTP/2), ssh (looks like SSH), quic (UDP),"
			say "webrtc (looks like a video call), reality (looks like a real site),"
			say "cdn (through Cloudflare), dns (over DNS)."
			ask "Which, with spaces" "tls xhttp ssh quic webrtc"
			tls=
			for way in $answer; do
				case "$way" in
				tls) tls=yes ;;
				xhttp) xhttp=yes ;;
				ssh) ssh=yes ;;
				webrtc) webrtc=yes ;;
				quic) quic=yes ;;
				reality)
					ask "The real site reality looks like" www.microsoft.com
					reality=$answer
					;;
				cdn)
					ask "The name at Cloudflare, proxied, pointing here (cdn.example.com)" ""
					cdn=$answer
					;;
				dns)
					ask "The zone the server answers DNS for (t.example.com)" ""
					zone=$answer
					;;
				*) fail "there is no way in called $way" ;;
				esac
			done
			ask "The first user's name" user1
			first=$answer
			if agree "Let NovraPanel manage this server?" n; then
				freeport t 8090 8091 8092 9090 9091
				ask "The port of its API, for the panel" "$port"
				panel=$answer
				taken=" "
			fi
		fi
		say
	fi
	plain "the zone" "$zone"
	plain "the name" "$name"
	plain "the user" "$first"
	plain "the address to listen on" "$listen"
	plain "the address to listen on for TLS" "$tlslisten"
	plain "the version" "$version"
	plain "the real site" "$reality"
	plain "the CDN's name" "$cdn"
	plain "the QUIC ports" "$quicports"
	plain "the website's directory" "$webroot"
	plain "the certificate's file" "$ownfile"
	plain "the key's file" "$ownkey"
	case "$version" in
	'' | v[0-9]*.[0-9]*.[0-9]*) ;;
	*) fail "a release is named like v0.30.0, not $version" ;;
	esac
	if [ -n "$ownfile$ownkey" ] && { [ -z "$ownfile" ] || [ -z "$ownkey" ]; }; then
		fail "-cert-file and -cert-key go together"
	fi
	case "$email" in
	*[!A-Za-z0-9_.@+-]*) fail "the email may hold only letters, digits and _ . @ + -" ;;
	esac
	case $panel in
		'' | [1-9] | [1-9][0-9] | [1-9][0-9][0-9] | [1-9][0-9][0-9][0-9] | [1-5][0-9][0-9][0-9][0-9] | 6[0-4][0-9][0-9][0-9] | 65[0-4][0-9][0-9] | 655[0-2][0-9] | 6553[0-5]) ;;
		*) fail "-panel needs a TCP port, such as 8090" ;;
	esac
	case $quicports in
		'' | [0-9]*-[0-9]*) ;;
		*) fail "-quic-ports needs a range of ports, such as 20000-20100" ;;
	esac
	case $quicports in
		*[!0-9-]* | *-*-*) fail "-quic-ports needs a range of ports, such as 20000-20100" ;;
	esac
	# The real site on its port for HTTPS, if none is given.
	case $reality in
		'' | *:*) ;;
		*) reality=$reality:443 ;;
	esac
	if [ -n "$join" ]; then
		case "$join" in
		https://*/join/*) ;;
		*) fail "-join takes the address the panel's Add server gives, which starts with https:// and has /join/ in it" ;;
		esac
		case "$join" in
		*[!A-Za-z0-9_.,:/?=\&%#-]*) fail "the address given to -join has something that is not in such an address" ;;
		esac
		[ -z "$bare$removing" ] || fail "-join sets the server up with its ways for the panel: not with -bare or -uninstall"
		[ -z "$userset" ] || fail "-join makes no user here: the panel makes them"
		first=
		[ -n "$panel" ] || panel=8090
	fi
	if [ -n "$here" ]; then
		[ -z "$bare$removing$join$panel" ] || fail "-panel-here is for a panel on this machine: not with -bare, -join, -panel or -uninstall"
		[ -z "$userset" ] || fail "-panel-here makes no user here: the panel makes them"
		command -v novra-panel > /dev/null 2>&1 || fail "-panel-here needs NovraPanel installed on this machine first"
		first=
	fi
	# Nothing said of the ways in, the first time: the usual ones.
	if [ -z "$advanced$bare$removing" ] && [ ! -e "$CONFIG" ] && [ -n "$tls" ] && [ -z "$zone$reality$cdn$quic$xhttp$ssh$webrtc" ]; then
		xhttp=yes ssh=yes quic=yes webrtc=yes
	fi
	[ -n "$removing" ] || [ -z "$purging" ] || fail "-purge goes with -uninstall"
	if [ -n "$bare" ] && [ -z "$removing" ]; then
		if [ -n "$zone$reality$cdn$quic$xhttp$ssh$webrtc$acme$le$listen$tlslisten$resolvers" ]; then
			fail "-bare makes a server with no way in: add its ways in NovraPanel, not here"
		fi
		[ -z "$userset" ] || fail "-bare makes a server with no user: add the users in NovraPanel"
		[ -n "$panel" ] || panel=8090
		tls=
	fi
	if [ -z "$removing$bare" ]; then
		[ -n "$tls$zone$reality$cdn$quic$xhttp$ssh$webrtc" ] || fail "with -no-tls a server needs another way in: -zone, -reality, -cdn, -quic, -xhttp, -ssh or -webrtc (-help says more)"
		[ -z "$acme" ] || [ -n "$name" ] || fail "-acme needs -name, the name Let's Encrypt is to check"
		[ -z "$acme" ] || [ -z "$le" ] || fail "-acme or -le, not both"
		[ -n "$le" ] || [ -z "$webroot$email" ] || fail "-webroot and -email go with -le"
		[ -z "$ownfile" ] || [ -z "$le$acme" ] || fail "one certificate: -le, -acme or -cert-file"
		[ -n "$tls" ] || [ -z "$acme$name$tlslisten" ] || fail "-name, -acme and -tls-listen are for the way in over TLS, which -no-tls leaves out"
	fi

	machine
	if [ -n "$removing" ]; then
		uninstall "$purging"
		return
	fi
	ready

	# The program: a file that was given, or a release, fetched and
	# compared with the checksums of that release.
	if [ -n "$binary" ]; then
		[ -f "$binary" ] || fail "there is no file $binary"
		cp "$binary" "$work/novra-server"
	else
		case "$(uname -m)" in
		x86_64 | amd64) arch=amd64 ;;
		aarch64 | arm64) arch=arm64 ;;
		armv6l | armv7l | armv8l | arm) arch=arm ;;
		mips) arch=mips ;;
		mipsel | mipsle) arch=mipsle ;;
		*) fail "no release is built for this kind of processor ($(uname -m)); build the program from $REPO and give it with -binary" ;;
		esac
		if [ -z "$from" ]; then
			if [ -n "$version" ]; then from=$REPO/releases/download/$version; else from=$REPO/releases/latest/download; fi
		fi
		file=novra-server-linux-$arch
		say "Fetching $from/$file"
		fetch "$from/$file" "$work/novra-server" || fail "the program could not be fetched from $from"
		fetch "$from/sha256sums.txt" "$work/sha256sums.txt" || fail "the checksums of the release could not be fetched from $from"
		want=$(sed -n "s/^\([0-9a-f]\{64\}\) [ *]$file\$/\1/p" "$work/sha256sums.txt" | head -n 1)
		got=$(sha256sum "$work/novra-server" | cut -d' ' -f1)
		[ -n "$want" ] || fail "the checksums of the release do not name $file"
		[ "$want" = "$got" ] || fail "what was fetched is not what the checksums of the release name: $got, not $want"
	fi
	# It is tried where it will live: a temporary directory may not allow
	# programs to run.
	install -m 0755 "$work/novra-server" "$BIN.new"
	is=$("$BIN.new" version) || fail "the program does not run on this machine"
	"$BIN.new" help 2> /dev/null | grep -q 'novra-server init' ||
		fail "this release of novra-server has no configuration file ($is); install a newer one"

	# Where the world reaches this machine.
	[ -n "${address:-}" ] || find_address

	# Set up again: what was there goes aside, kept, before anything new
	# is written. Its users' links no longer reach the server.
	if [ -n "$again" ]; then
		aside=$DIR.before-$(date +%Y%m%d-%H%M%S)
		mv "$DIR" "$aside"
		say "What was in $DIR is kept in $aside."
	fi

	# A server set up before the configuration file: its zone, from its
	# unit, and its key, which the links given out then hold.
	before=
	if [ ! -e "$CONFIG" ] && [ -e "$KEY" ] && [ -z "$bare" ]; then
		before=yes
		if [ -z "$zone" ] && [ -e "$UNIT" ]; then
			zone=$(sed -n 's/^ExecStart=.* -zone \([^ ]*\).*/\1/p' "$UNIT" | head -n 1)
			plain "the zone of the server set up before" "$zone"
		fi
		[ -n "$zone" ] || fail "a key from a server set up before is here, and its zone is not known: give it with -zone"
	fi

	if [ ! -e "$CONFIG" ]; then
		# Where to answer DNS: port 53 on every address, unless something
		# has the port on this machine alone, as the resolver of systemd
		# does on 127.0.0.53; then on the machine's own address, which
		# that leaves free.
		if [ -n "$zone" ] && [ -z "$listen" ]; then
			loopback=
			for at in $( (listening u 53 && listening t 53) | sort -u); do
				case "$at" in
				127.*:53 | \[::1\]*:53) loopback=yes ;;
				*)
					say "Port 53 is taken on this machine:" >&2
					(ss -lunp 'sport = :53' && ss -H -ltnp 'sport = :53') 2> /dev/null | sed 's/^/  /' >&2
					fail "something already answers DNS here, at $at; stop it, or give the address to answer on with -listen"
					;;
				esac
			done
			if [ -z "$loopback" ]; then
				listen=:53
			elif [ -n "$address" ]; then
				listen=$address:53
			else
				fail "a resolver of this machine has port 53 on loopback, and the machine's own address could not be found; give the address to answer on with -listen"
			fi
		fi
		if [ -n "$tls$reality$quic$xhttp$ssh$webrtc$bare" ] && [ -z "$name" ] && [ -z "$address" ]; then
			fail "this machine's address could not be found, which the links need; give the server's name with -name"
		fi
		# Each way on its port where nothing has it, and on another, free,
		# where something does: a website or another server here is left
		# alone.
		if [ -n "$tls" ]; then
			if [ -n "$tlslisten" ]; then
				for at in $(listening t "${tlslisten##*:}" | sort -u); do
					fail "something already answers on port ${tlslisten##*:} here, at $at; give another address with -tls-listen, or none for a port that is free"
				done
				taken="${taken}t/${tlslisten##*:} "
			else
				freeport t 443 8443 2096 2087 2083
				taken_note TLS 443 "$port" t
				tlslisten=:$port
			fi
		fi
		realitylisten=
		if [ -n "$reality" ]; then
			freeport t 443 8443 2087 2053
			taken_note reality 443 "$port" t
			realitylisten=:$port
		fi
		cdnlisten=
		if [ -n "$cdn" ]; then
			# Port 80 is left to Let's Encrypt where it checks this machine.
			if [ -n "$le" ] && [ -z "$webroot" ]; then
				freeport t 8080 8880 2052 2082 2086 2095
			else
				freeport t 80 8080 8880 2052 2082 2086 2095
				taken_note "the CDN's way" 80 "$port" t
			fi
			cdnlisten=:$port
		fi
		quiclisten=
		if [ -n "$quic" ]; then
			freeport u 443 8443 2053
			taken_note QUIC 443 "$port" u
			quiclisten=:$port
		fi
		xhttplisten=
		if [ -n "$xhttp" ]; then
			freeport t 2053 2083 2087 2096 8443
			xhttplisten=:$port
		fi
		sshlisten=
		if [ -n "$ssh" ]; then
			freeport t 2222 22222 2022
			sshlisten=:$port
		fi
		webrtclisten=
		if [ -n "$webrtc" ]; then
			freeport u 7882 10000 50000
			webrtclisten=:$port
		fi
		# The management API, on the loopback.
		freeport t 8090 8091 8092 8093 8094
		taken_note "the management API" 8090 "$port" t
		apilisten=127.0.0.1:$port
	else
		# A server installed before: its management API, where something
		# else has taken its port since, or had it then, moves to one that
		# is free, as the ways it has keep theirs.
		apiat=$("$BIN.new" api -config "$CONFIG" 2> /dev/null) || apiat=
		apiport=${apiat##*:}
		case "$apiport" in '' | *[!0-9]*) apiport= ;; esac
		if [ -n "$apiport" ] && [ -n "$(listening t "$apiport")" ]; then
			freeport t 8090 8091 8092 8093 8094
			taken_note "the management API" "$apiport" "$port" t
			"$BIN.new" api -config "$CONFIG" -listen "${apiat%:*}:$port" > /dev/null 2>&1 ||
				fail "the management API could not be moved to port $port"
		fi
	fi
	# The panel's port, where something else has it: another.
	if [ -n "$panel" ] && [ -n "$(listening t "$panel")" ]; then
		wanted=$panel
		freeport t "$panel" 8090 8091 9090 9091
		taken_note "the API for the panel" "$wanted" "$port" t
		panel=$port
	fi

	# The user the server runs as. Its directory: root's, where the server
	# may write its configuration back when its users are changed, and
	# read its keys.
	if ! id "$RUNAS" > /dev/null 2>&1; then
		useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin "$RUNAS"
	fi
	install -d -m 0770 -o root -g "$RUNAS" "$DIR"

	# A certificate from Let's Encrypt, for the name or for this machine's
	# address, proven on port 80: by a server of novra-server's own for
	# the moment, or through the files of a website that has the port.
	certfile=
	certkey=
	if [ -n "$le" ]; then
		lefor=${lename:-${name:-$address}}
		[ -n "$lefor" ] || fail "this machine's address could not be found, which Let's Encrypt is to check; give the server's name with -name"
		case "$lefor" in
		10.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].* | 127.* | 169.254.* | \
			100.6[4-9].* | 100.[7-9][0-9].* | 100.1[01][0-9].* | 100.12[0-7].*)
			fail "$lefor is an address of a private network, which Let's Encrypt cannot reach; give the server's name with -name, or leave -le out"
			;;
		esac
		set -- cert get "$lefor" -config "$CONFIG"
		[ -z "$email" ] || set -- "$@" -email "$email"
		if [ -n "$webroot" ]; then
			[ -d "$webroot" ] || fail "there is no directory $webroot"
			set -- "$@" -challenge webroot -webroot "$webroot"
		else
			for at in $(listening t 80 | sort -u); do
				who=$(holder t 80)
				fail "Let's Encrypt checks this machine on port 80, which ${who:-something} has here, at $at; give the directory of the website there with -webroot DIR"
			done
			set -- "$@" -challenge http
		fi
		# A server installed before takes it in its ways that have one.
		[ ! -e "$CONFIG" ] || set -- "$@" -use tls,xhttp,quic,cdn
		say "Asking Let's Encrypt for a certificate for $lefor (TCP port 80 must be open to the world)..."
		"$BIN.new" "$@" > "$work/cert" 2> "$work/cert-errors" || {
			cat "$work/cert-errors" >&2
			fail "Let's Encrypt gave no certificate for $lefor (what it said is above)"
		}
		chown -R "$RUNAS:$RUNAS" "$DIR/certs"
		certfile=$DIR/certs/$lefor/cert.pem
		certkey=$DIR/certs/$lefor/key.pem
		[ -e "$certfile" ] || fail "the certificate is not where it should be: $certfile"
		grep '^Used for\|^No way' "$work/cert" || true
	fi
	# Your own certificate: copied beside the configuration, where the
	# server, which runs as its own user, reads it.
	if [ -n "$ownfile" ]; then
		[ -f "$ownfile" ] || fail "there is no file $ownfile"
		[ -f "$ownkey" ] || fail "there is no file $ownkey"
		if [ -e "$CONFIG" ]; then
			"$BIN.new" cert files "$ownfile" "$ownkey" -config "$CONFIG" -use tls,xhttp,quic,cdn > "$work/cert" 2> "$work/cert-errors" || {
				cat "$work/cert-errors" >&2
				fail "the certificate files could not be used (what novra-server said is above)"
			}
			grep '^Used for\|^No way' "$work/cert" || true
		else
			install -d -m 0750 -o "$RUNAS" -g "$RUNAS" "$DIR/certs" "$DIR/certs/own"
			install -m 0600 -o "$RUNAS" -g "$RUNAS" "$ownfile" "$DIR/certs/own/cert.pem"
			install -m 0600 -o "$RUNAS" -g "$RUNAS" "$ownkey" "$DIR/certs/own/key.pem"
			certfile=$DIR/certs/own/cert.pem
			certkey=$DIR/certs/own/key.pem
		fi
	fi

	# The configuration, the first time: checked whole before anything
	# running is touched, as init writes nothing it would not run.
	made=
	if [ ! -e "$CONFIG" ] && [ -n "$bare" ]; then
		set -- init -config "$CONFIG" -bare -api "$apilisten" -address "${name:-$address}"
		# shellcheck disable=SC2086 # what follows -- is several arguments
		"$BIN.new" "$@" $extra > "$work/init" 2> "$work/init-errors" || {
			cat "$work/init-errors" >&2
			fail "the configuration could not be written (what novra-server said is above)"
		}
		made=yes
	elif [ ! -e "$CONFIG" ]; then
		set -- init -config "$CONFIG" -user "$first" -api "$apilisten"
		[ -z "$certfile" ] || set -- "$@" -certificate "$certfile" -certificate-key "$certkey"
		if [ -n "$zone" ]; then
			[ -n "$resolvers" ] || resolvers=" -resolver 8.8.8.8 -resolver 1.1.1.1"
			# shellcheck disable=SC2086 # the resolvers are several arguments
			set -- "$@" -zone "$zone" -dns-listen "$listen" $resolvers
		fi
		if [ -n "$tls" ]; then
			set -- "$@" -tls-listen "$tlslisten"
			[ -z "$name" ] || set -- "$@" -name "$name"
			[ -z "$address" ] || [ -n "$name" ] || set -- "$@" -address "$address"
			[ -z "$acme" ] || set -- "$@" -acme
		else
			set -- "$@" -no-tls
			[ -z "$name" ] || set -- "$@" -name "$name"
			[ -z "$address" ] || [ -n "$name" ] || set -- "$@" -address "$address"
		fi
		[ -z "$reality" ] || set -- "$@" -reality-target "$reality" -reality-listen "$realitylisten"
		[ -z "$cdn" ] || set -- "$@" -cdn-host "$cdn" -cdn-listen "$cdnlisten"
		[ -z "$xhttp" ] || set -- "$@" -xhttp -xhttp-listen "$xhttplisten"
		[ -z "$ssh" ] || set -- "$@" -ssh -ssh-listen "$sshlisten"
		[ -z "$webrtc" ] || set -- "$@" -webrtc -webrtc-listen "$webrtclisten"
		if [ -n "$quic" ]; then
			set -- "$@" -quic -quic-listen "$quiclisten"
			[ -z "$quicports" ] || set -- "$@" -quic-ports "$quicports"
			[ -z "$quicobfs" ] || set -- "$@" -quic-obfs
		fi
		[ -z "$before" ] || set -- "$@" -keyless
		# shellcheck disable=SC2086 # what follows -- is several arguments
		"$BIN.new" "$@" $extra > "$work/init" 2> "$work/init-errors" || {
			cat "$work/init-errors" >&2
			fail "the configuration could not be written (what novra-server said is above)"
		}
		made=yes
	elif [ -z "$join$here" ] && { [ -n "$zone$name$acme$listen$tlslisten$resolvers$extra$reality$cdn$quic$xhttp$ssh$webrtc$bare" ] || [ -z "$tls" ] || [ "$first" != user1 ]; }; then
		say "The configuration $CONFIG is kept; what shapes it is used the first time only."
		[ -z "$bare" ] || say "To start from nothing, for the panel: install.sh -uninstall -purge, and then this again."
	fi
	chown "$RUNAS:$RUNAS" "$CONFIG"
	chmod 0600 "$CONFIG"

	# For NovraPanel on this machine: the API over HTTPS, on the loopback
	# where it is, and a line that says so.
	if [ -n "$here" ]; then
		apiat=$("$BIN.new" api -config "$CONFIG" 2> /dev/null) || apiat=127.0.0.1:8090
		"$BIN.new" panel -config "$CONFIG" -listen "127.0.0.1:${apiat##*:}" -address 127.0.0.1 > "$work/panel" 2> "$work/panel-errors" || {
			cat "$work/panel-errors" >&2
			fail "the management API could not be made ready for the panel (what novra-server said is above)"
		}
	fi
	# For NovraPanel: the API over HTTPS on the port asked for, and the line
	# the panel is given. The machine's address is said where the
	# configuration names none.
	if [ -n "$panel" ]; then
		"$BIN.new" panel -config "$CONFIG" -listen "$panel" > "$work/panel" 2> "$work/panel-errors" ||
			{ [ -n "$address" ] && "$BIN.new" panel -config "$CONFIG" -listen "$panel" -address "$address" > "$work/panel" 2> "$work/panel-errors"; } || {
			cat "$work/panel-errors" >&2
			fail "the management API could not be made ready for the panel (what novra-server said is above)"
		}
	fi
	for f in "$KEY" "$DIR/tls.crt" "$DIR/tls.key" "$DIR/api.crt" "$DIR/api.key" "$DIR/ssh_host_ed25519_key" "$DIR/webrtc.pem"; do
		if [ -e "$f" ]; then
			chown "root:$RUNAS" "$f"
			chmod 0640 "$f"
		fi
	done

	# What is running now, if this is not the first time, is kept until
	# the new one is seen to run.
	was=
	if [ -e "$BIN" ] && { [ -e "$UNIT" ] || [ -e "$RC" ]; } && svc_running; then
		was=$("$BIN" version 2> /dev/null || echo "another novra-server")
		cp -p "$BIN" "$work/was-program"
		[ ! -e "$UNIT" ] || cp -p "$UNIT" "$work/was-unit"
	fi

	mv -f "$BIN.new" "$BIN"
	if [ "$init" = systemd ]; then
		cat > "$UNIT" << EOF
[Unit]
Description=Novra server
Documentation=$REPO
After=network-online.target
Wants=network-online.target
# It is started again however often it takes: after a boot, the address it
# answers on may not be there yet.
StartLimitIntervalSec=0

[Service]
ExecStart=$BIN run -config $CONFIG
ExecReload=/bin/kill -HUP \$MAINPID
User=$RUNAS
Group=$RUNAS
Restart=always
RestartSec=2
LimitNOFILE=1048576

# It may take ports 53 and 443, and nothing else that needs root.
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true

# It writes its configuration back when its users are changed, and what
# they used to its own directory; the machine's other files are not its
# to change.
ProtectSystem=strict
ReadWritePaths=$DIR
StateDirectory=novra-server
StateDirectoryMode=0700
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
RestrictNamespaces=true
RestrictRealtime=true
LockPersonality=true
MemoryDenyWriteExecute=true
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
EOF
	else
		cat > "$RC" << EOF
#!/sbin/openrc-run
# The Novra server: written by its installer.
name="novra-server"
description="Novra server"
command="$BIN"
command_args="run -config $CONFIG"
command_user="$RUNAS:$RUNAS"
supervisor="supervise-daemon"
respawn_delay=2
respawn_max=0
capabilities="^cap_net_bind_service"
rc_ulimit="-n 65536"
output_log="$LOG"
error_log="$LOG"
extra_started_commands="reload"

depend() {
	need net
	after firewall
}

start_pre() {
	checkpath -d -o $RUNAS:$RUNAS -m 0700 "$STATE"
	checkpath -f -o $RUNAS:$RUNAS -m 0640 "$LOG"
}

reload() {
	ebegin "Having novra-server read its file again"
	supervise-daemon "\$RC_SVCNAME" --signal HUP
	eend \$?
}
EOF
		chmod 0755 "$RC"
	fi
	updater
	bbr
	sockets
	[ -z "$lightwarp" ] || lightwarp_setup "$lightwarp"
	if [ "$init" = systemd ]; then
		systemctl daemon-reload
		systemctl enable --now "$SERVICE-update.path" > /dev/null 2>&1 ||
			warn "The watcher that lets a panel bring this server up to date could not be started."
		systemctl enable "$SERVICE" > /dev/null 2>&1 || fail "the service could not be made to start with the machine"
	else
		rc-update add "$SERVICE-update" default > /dev/null 2>&1 || true
		# Not started again where it runs: it may be what runs this.
		rc-service "$SERVICE-update" status > /dev/null 2>&1 || rc-service "$SERVICE-update" start > /dev/null 2>&1 ||
			warn "The watcher that lets a panel bring this server up to date could not be started."
		rc-update add "$SERVICE" default > /dev/null 2>&1 || fail "the service could not be made to start with the machine"
	fi
	# What an earlier one did, restarts counted against it, is forgotten.
	svc_restart

	# It has started if it is still there after a moment, and was not
	# started a second time.
	if ! svc_steady; then
		svc_log
		if [ -n "$was" ]; then
			install -m 0755 "$work/was-program" "$BIN.new"
			mv -f "$BIN.new" "$BIN"
			if [ -e "$work/was-unit" ]; then
				cp -p "$work/was-unit" "$UNIT"
				systemctl daemon-reload
			fi
			svc_restart
			fail "the new novra-server did not stay up (what it said is above); the one that ran before is back"
		fi
		svc_off
		fail "novra-server did not stay up; what it said is above"
	fi

	# Every way in serving: one that cannot listen does not stop the
	# others, and is said here.
	if "$BIN" ways check -config "$CONFIG" > "$work/check" 2>&1; then
		:
	elif grep -q 'cannot listen' "$work/check"; then
		say
		say "Some ways in cannot listen; the others are served, and these are tried again"
		say "every 30 s. Give them another port (novra-server ways port N PORT), or free theirs:"
		grep 'cannot listen:' "$work/check" | sed 's/^/  /'
	fi

	# Handed to the panel, which reaches the server before it answers.
	joined=
	if [ -n "$here" ]; then
		panelconfig=/etc/novra-panel/config.json
		if novra-panel add "$(cat "$work/panel")" -name "$(hostname -s 2> /dev/null || echo 'this machine')" -config "$panelconfig" > "$work/join" 2> "$work/join-errors"; then
			joined=yes
		fi
		# The panel's file of servers is its own to write again.
		[ ! -e "${panelconfig%/*}/servers.json" ] || chown novra-panel:novra-panel "${panelconfig%/*}/servers.json" 2> /dev/null || true
	fi
	if [ -n "$join" ]; then
		say "Handing this server to the panel..."
		if "$BIN" join "$join" -config "$CONFIG" -line "$(cat "$work/panel")" > "$work/join" 2> "$work/join-errors"; then
			joined=yes
		fi
	fi

	# What the configuration says, as it now is.
	zone=$(sed -n 's/^ *"zone": "\([^"]*\)".*/\1/p' "$CONFIG" | head -n 1)
	dnsat=$(awk '/"type": "dns"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	tlsat=$(awk '/"type": "tls"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	grep -q '"type": "tls"' "$CONFIG" && tlsat=${tlsat:-:443}
	grep -q '"type": "dns"' "$CONFIG" && dnsat=${dnsat:-:53}
	realityat=$(awk '/"type": "reality"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	cdnat=$(awk '/"type": "cdn"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	quicat=$(awk '/"type": "quic"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	xhttpat=$(awk '/"type": "xhttp"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	sshat=$(awk '/"type": "ssh"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	webrtcat=$(awk '/"type": "webrtc"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	quichop=$(sed -n 's/^ *"ports": "\([^"]*\)".*/\1/p' "$CONFIG" | head -n 1)
	cdnhost=$(sed -n 's/^ *"host": "\([^"]*\)".*/\1/p' "$CONFIG" | head -n 1)
	grep -q '"type": "reality"' "$CONFIG" && realityat=${realityat:-:443}
	grep -q '"type": "cdn"' "$CONFIG" && cdnat=${cdnat:-:80}
	grep -q '"type": "quic"' "$CONFIG" && quicat=${quicat:-:443}
	grep -q '"type": "xhttp"' "$CONFIG" && xhttpat=${xhttpat:-:443}
	grep -q '"type": "ssh"' "$CONFIG" && sshat=${sshat:-:22}
	grep -q '"type": "webrtc"' "$CONFIG" && webrtcat=${webrtcat:-:7882}

	# The zone's name server is a name beside the zone, not inside it.
	ns=
	if [ -n "$zone" ]; then
		label=${zone%%.*}
		parent=${zone#*.}
		case "$parent" in
		*.*) ns=ns-$label.$parent ;;
		esac
	fi
	privately=
	! private "$address" || privately=yes

	say
	say "$green═══════════════════════════════════════════════════════$off"
	if [ -n "$was" ]; then
		say "$green  novra-server is brought up to date$off"
	else
		say "$green  novra-server is installed$off"
	fi
	say "$green═══════════════════════════════════════════════════════$off"
	say "$is"
	if [ -n "$was" ]; then
		say "It takes the place of: $was"
	fi
	say "It runs as the service $SERVICE, from $CONFIG."
	say "It is a service of $init."
	[ -z "$tlsat" ] || say "It answers TLS on $tlsat."
	[ -z "$realityat" ] || say "It answers reality on $realityat."
	[ -z "$cdnat" ] || say "It answers the CDN for $cdnhost on $cdnat."
	[ -z "$quicat" ] || say "It answers QUIC on UDP $quicat${quichop:+ and on UDP $quichop}."
	[ -z "$xhttpat" ] || say "It answers XHTTP on $xhttpat."
	[ -z "$sshat" ] || say "It answers SSH on $sshat."
	[ -z "$webrtcat" ] || say "It answers WebRTC on UDP $webrtcat."
	[ -z "$dnsat" ] || say "It answers DNS for the zone $zone on $dnsat."
	say
	say "What is left to do:"
	say
	ports=
	[ -z "$tlsat" ] || ports="TCP port ${tlsat##*:}"
	[ -z "$realityat" ] || ports="${ports:+$ports, }TCP port ${realityat##*:}"
	[ -z "$cdnat" ] || ports="${ports:+$ports, }TCP port ${cdnat##*:}"
	[ -z "$quicat" ] || ports="${ports:+$ports, }UDP port ${quicat##*:}${quichop:+ and UDP ports $quichop}"
	[ -z "$xhttpat" ] || ports="${ports:+$ports, }TCP port ${xhttpat##*:}"
	[ -z "$sshat" ] || ports="${ports:+$ports, }TCP port ${sshat##*:}"
	[ -z "$webrtcat" ] || ports="${ports:+$ports, }UDP port ${webrtcat##*:}"
	[ -z "$le" ] || [ -n "$webroot" ] || ports="${ports:+$ports, }TCP port 80 (for Let's Encrypt)"
	[ -z "$panel" ] || ports="${ports:+$ports, }TCP port $panel (for the panel alone, if you can)"
	[ -z "$dnsat" ] || ports="${ports:+$ports, and }port 53 for UDP and for TCP"
	say "1. Open $ports to this machine: in its own firewall"
	say "   if it has one, and at the provider if that filters."
	if command -v ufw > /dev/null 2>&1 && ufw status 2> /dev/null | grep -q '^Status: active'; then
		say "   This machine's firewall is ufw:"
		[ -z "$tlsat" ] || say "     ufw allow ${tlsat##*:}/tcp"
		[ -z "$realityat" ] || say "     ufw allow ${realityat##*:}/tcp"
		[ -z "$cdnat" ] || say "     ufw allow ${cdnat##*:}/tcp"
		[ -z "$quicat" ] || say "     ufw allow ${quicat##*:}/udp"
		[ -z "$quichop" ] || say "     ufw allow $(printf %s "$quichop" | tr - :)/udp"
		[ -z "$xhttpat" ] || say "     ufw allow ${xhttpat##*:}/tcp"
		[ -z "$sshat" ] || say "     ufw allow ${sshat##*:}/tcp"
		[ -z "$webrtcat" ] || say "     ufw allow ${webrtcat##*:}/udp"
		[ -z "$le" ] || [ -n "$webroot" ] || say "     ufw allow 80/tcp"
		[ -z "$panel" ] || say "     ufw allow $panel/tcp"
		[ -z "$dnsat" ] || say "     ufw allow 53"
	elif [ "$init" = systemd ] && systemctl is-active --quiet firewalld 2> /dev/null; then
		say "   This machine's firewall is firewalld:"
		[ -z "$tlsat" ] || say "     firewall-cmd --permanent --add-port=${tlsat##*:}/tcp"
		[ -z "$realityat" ] || say "     firewall-cmd --permanent --add-port=${realityat##*:}/tcp"
		[ -z "$cdnat" ] || say "     firewall-cmd --permanent --add-port=${cdnat##*:}/tcp"
		[ -z "$quicat" ] || say "     firewall-cmd --permanent --add-port=${quicat##*:}/udp"
		[ -z "$quichop" ] || say "     firewall-cmd --permanent --add-port=$quichop/udp"
		[ -z "$xhttpat" ] || say "     firewall-cmd --permanent --add-port=${xhttpat##*:}/tcp"
		[ -z "$sshat" ] || say "     firewall-cmd --permanent --add-port=${sshat##*:}/tcp"
		[ -z "$webrtcat" ] || say "     firewall-cmd --permanent --add-port=${webrtcat##*:}/udp"
		[ -z "$le" ] || [ -n "$webroot" ] || say "     firewall-cmd --permanent --add-port=80/tcp"
		[ -z "$panel" ] || say "     firewall-cmd --permanent --add-port=$panel/tcp"
		[ -z "$dnsat" ] || say "     firewall-cmd --permanent --add-service=dns"
		say "     firewall-cmd --reload"
	fi
	say
	step=2
	if [ -n "$dnsat" ]; then
		say "$step. Where the DNS of the domain is kept, make two records:"
		say
		if [ -n "$ns" ]; then
			record="     %-$((${#ns} + 1))s  %-4s %s\n"
			# shellcheck disable=SC2059 # the format is made here: its width is the longer name's
			printf "$record" "$ns." A "${address:-the address of this machine}" "$zone." NS "$ns."
		else
			say "     a name outside $zone, with an A record: ${address:-the address of this machine}"
			say "     $zone.   NS   that name"
		fi
		say
		if [ -n "$privately" ]; then
			say "   $address is an address of a private network. The A record takes the"
			say "   address the world reaches this machine by, which the provider shows."
			say
		fi
		step=3
	fi
	if [ -n "$cdnat" ]; then
		say "$step. At Cloudflare, where the domain of $cdnhost is kept: an A record"
		say "   for $cdnhost with ${address:-the address of this machine}, proxied (the orange"
		say "   cloud); under SSL/TLS, the mode Flexible (Cloudflare then speaks plain"
		say "   HTTP to port 80 here); under Network, WebSockets on."
		if [ "${cdnat##*:}" != 80 ]; then
			say "   Port 80 is not the CDN's way's here: under Rules, an Origin Rule for"
			say "   $cdnhost that sends it to port ${cdnat##*:}."
		fi
		say
		step=$((step + 1))
	fi
	if [ -n "$bare$join$here" ]; then
		:
	elif [ -n "$made" ]; then
		say "$step. Give $first this link. They paste it into the app, or scan the"
		say "   code with it:"
		say
		"$BIN" user show "$first" -qr -config "$CONFIG" | sed -n '/^link:$/,$p' | sed 1d | sed 's/^/  /'
		say
		if [ -n "$before" ]; then
			say "   The links given out before the users came keep working: this"
			say "   server lets clients without a user key in (\"keyless\" in the"
			say "   configuration). Give people links of their own, and then turn that off."
			say
		fi
	else
		say "$step. The users, and what each has used:"
		"$BIN" user list -config "$CONFIG" | sed 's/^/     /'
		say
		say "   A user's link, and its code:  novra-server user show NAME -qr"
		say
	fi
	[ -n "$bare$join$here" ] || step=$((step + 1))
	if [ -n "$joined" ] && [ -n "$here" ]; then
		say "$step. It is in NovraPanel on this machine. Add its customers there; their links"
		say "   and pages come from there."
		say
	elif [ -n "$joined" ]; then
		say "$step. $(cat "$work/join")"
		say "   Add its customers in the panel; their links and pages come from there."
		say
	elif [ -n "$here" ]; then
		say "$step. NovraPanel here did not take it:"
		sed 's/^novra-panel: /   /' "$work/join-errors"
		say "   Add it in the page by hand (Add server, then \"by its line\") with this line:"
		say
		sed 's/^/     /' "$work/panel"
		say
	elif [ -n "$join" ]; then
		say "$step. The panel did not take this server:"
		sed 's/^novra-server: /   /' "$work/join-errors"
		say "   When that is put right, add it in the panel by hand (Add server, then"
		say "   \"by its line\") with this line, which holds the key to its users:"
		say
		sed 's/^/     /' "$work/panel"
		say
	elif [ -n "$panel" ]; then
		say "$step. In NovraPanel, add this server with this line. It holds the key to"
		say "   the server's users: keep it to yourself."
		say
		sed 's/^/     /' "$work/panel"
		say
		if [ -n "$bare" ]; then
			say "   It has no way in and no user yet: add them in the panel (Ways, Users);"
			say "   they serve at once. Open each way's port to this machine as you add it."
			say
		fi
	fi
	warn "The key is $KEY. Keep a copy of it, and of"
	warn "$CONFIG: the links people have work only with a server that"
	warn "has this key."
	say
	commands
}

# commands prints what novra-server does, afterwards.
commands() {
	say "$blue┌──────────────────────────────────────────────────────────────────┐$off"
	for c in \
		"novra-server|the menu: users, ways, routing, more" \
		"novra-server user add NAME|a user (-quota 50GB -days 30)" \
		"novra-server user list|the users, and what they used" \
		"novra-server user show NAME|a user's link (-qr: its code)" \
		"novra-server start|start it" \
		"novra-server stop|stop it" \
		"novra-server restart|start it again" \
		"novra-server status|how it is" \
		"novra-server enable|start it with the machine" \
		"novra-server disable|do not start it with the machine" \
		"novra-server log|what it wrote last (-f: and next)" \
		"novra-server update|the latest release" \
		"novra-server uninstall|remove it"; do
		printf '%s│%s %-28s %-36s%s│%s\n' "$blue" "$off" "${c%%|*}" "${c#*|}" "$blue" "$off"
	done
	say "$blue└──────────────────────────────────────────────────────────────────┘$off"
}

# Nothing runs before the whole script has arrived.
main "$@"
