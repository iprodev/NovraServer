#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Installs novra-server as a service on a Linux machine that runs systemd,
# and says what is left to do: the two DNS records, the port to open, and
# the link for clients.
#
#   curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh |
#     sudo sh -s -- -zone t.example.com
#
# Run again, it brings the program to the newest release and keeps the key.
# `sh install.sh -help` says the rest.
#
# It changes nothing but its own: the program in /usr/local/bin, the key in
# /etc/novra-server, a system user to run as, and one systemd unit. It opens
# no port in any firewall and touches no other service's settings.
set -euf
LC_ALL=C
export LC_ALL

REPO=https://github.com/iprodev/NovraServer
BIN=/usr/local/bin/novra-server
DIR=/etc/novra-server
KEY=$DIR/server.key
UNIT=/etc/systemd/system/novra-server.service
SERVICE=novra-server
RUNAS=novra-server

usage() {
	cat << EOF
usage: install.sh -zone ZONE [options] [-- arguments for the server]
       install.sh -uninstall [-purge]

Installs novra-server as a systemd service, or brings an installed one to
the newest release. The key is made once and kept.

  -zone ZONE        the tunnel's zone, for example t.example.com
  -resolver ADDR    a resolver for the link that is printed; may be given
                    more than once (8.8.8.8 and 1.1.1.1 if not given)
  -version vX.Y.Z   the release to install (the latest if not given)
  -from URL         where the release's files are, if not on GitHub
  -binary FILE      install this file instead of fetching a release
  -listen ADDR      the address to answer DNS on (port 53; on the machine's
                    own address if a local resolver has the port on loopback)
  -- ARGUMENTS      more arguments for \`novra-server run\`, for example
                    -allow-ports 80,443

  -uninstall        remove the service and the program; the key stays
  -purge            with -uninstall: remove the key and the user as well

$REPO
EOF
}

say() { printf '%s\n' "$*"; }

fail() {
	printf 'install: %s\n' "$*" >&2
	exit 1
}

# What goes into the service's command line is kept to what can be read as
# nothing but plain words: no quotes, no dollar or percent sign, nothing a
# shell or systemd would expand.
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
	systemctl disable --now "$SERVICE" > /dev/null 2>&1 || true
	rm -f "$UNIT" "$BIN" "$BIN.new"
	systemctl daemon-reload
	systemctl reset-failed "$SERVICE" > /dev/null 2>&1 || true
	if [ -z "$1" ]; then
		say "novra-server is removed. Its key is still in $DIR; -uninstall -purge removes that too."
		return
	fi
	rm -rf "$DIR"
	# The user is removed if it is the one made here.
	if [ "$(getent passwd "$RUNAS" | cut -d: -f6)" = /nonexistent ]; then
		userdel "$RUNAS" > /dev/null 2>&1 || true
	fi
	say "novra-server is removed, with its key and its user."
}

# The sockets that listen on port 53 (u: UDP, t: TCP), without the server's
# own: one address a line.
listening() {
	ss -H -l"$1"np 'sport = :53' 2> /dev/null | grep -v '"novra-server"' |
		awk '{ for (i = 1; i <= NF; i++) if ($i ~ /:53$/) { print $i; break } }'
}

main() {
	zone=
	version=
	from=
	binary=
	listen=
	resolvers=
	through=
	extra=
	removing=
	purging=

	while [ $# -gt 0 ]; do
		case "$1" in
		-zone | -version | -from | -binary | -listen | -resolver)
			[ $# -ge 2 ] || fail "$1 needs a value"
			case "$1" in
			-zone) zone=$2 ;;
			-version) version=$2 ;;
			-from) from=${2%/} ;;
			-binary) binary=$2 ;;
			-listen) listen=$2 ;;
			-resolver)
				plain "a resolver" "$2"
				resolvers="$resolvers -resolver $2"
				through="${through:+$through and }$2"
				;;
			esac
			shift 2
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
	plain "the zone" "$zone"
	plain "the address to listen on" "$listen"
	plain "the version" "$version"
	if [ -z "$removing" ]; then
		[ -z "$purging" ] || fail "-purge goes with -uninstall"
		[ -n "$zone" ] || fail "say which zone the tunnel has: -zone t.example.com (-help says more)"
	fi

	[ "$(uname -s)" = Linux ] || fail "this installs on Linux; elsewhere, take the program from $REPO/releases and run it yourself"
	[ "$(id -u)" = 0 ] || fail "run it as root (sudo)"
	if ! command -v systemctl > /dev/null 2>&1 || ! [ -d /run/systemd/system ]; then
		fail "this machine does not run systemd; take the program from $REPO/releases and start it the way this system starts its services"
	fi

	if [ -n "$removing" ]; then
		uninstall "$purging"
		return
	fi

	work=$(mktemp -d)
	trap 'rm -rf "$work" "$BIN.new"' EXIT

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

	# This machine's address on the network it reaches the world by.
	address=$(ip -4 route get 1.1.1.1 2> /dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n 1)

	# Where to answer DNS: port 53 on every address, unless something has
	# the port on this machine alone, as the resolver of systemd does on
	# 127.0.0.53; then on the machine's own address, which that leaves free.
	if [ -z "$listen" ]; then
		loopback=
		for at in $( (listening u && listening t) | sort -u); do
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

	# The user the server runs as, and the key, which is made once and
	# never again: every link holds its public half. The server may read
	# the key and not change it.
	if ! id "$RUNAS" > /dev/null 2>&1; then
		useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin "$RUNAS"
	fi
	install -d -m 0750 -o root -g "$RUNAS" "$DIR"
	if [ ! -e "$KEY" ]; then
		"$BIN.new" keygen -key "$KEY" > /dev/null
	fi
	chown "root:$RUNAS" "$KEY"
	chmod 0640 "$KEY"

	# The link, before anything running is touched: making it says whether
	# the zone and the resolvers are right. A server given a protocol or a
	# mode of its own needs links to match, which is its operator's to say.
	link=
	case " $extra " in
	*" -protocol "* | *" -mode "*) ;;
	*)
		if [ -z "$resolvers" ]; then
			resolvers=" -resolver 8.8.8.8 -resolver 1.1.1.1"
			through="8.8.8.8 and 1.1.1.1"
		fi
		# shellcheck disable=SC2086 # the resolvers are several arguments
		link=$("$BIN.new" link -zone "$zone" -key "$KEY" $resolvers) || fail "no link can be made for the zone $zone with these resolvers"
		;;
	esac

	# What is running now, if this is not the first time, is kept until
	# the new one is seen to run.
	was=
	if [ -e "$BIN" ] && [ -e "$UNIT" ] && systemctl is-active --quiet "$SERVICE"; then
		was=$("$BIN" version 2> /dev/null || echo "another novra-server")
		cp -p "$BIN" "$work/was-program"
		cp -p "$UNIT" "$work/was-unit"
	fi

	mv -f "$BIN.new" "$BIN"
	cat > "$UNIT" << EOF
[Unit]
Description=Novra server, the DNS tunnel of $zone
Documentation=$REPO
After=network-online.target
Wants=network-online.target
# It is started again however often it takes: after a boot, the address it
# answers on may not be there yet.
StartLimitIntervalSec=0

[Service]
ExecStart=$BIN run -zone $zone -key $KEY -listen $listen$extra
User=$RUNAS
Group=$RUNAS
Restart=always
RestartSec=2
LimitNOFILE=65536

# It may take port 53, and nothing else that needs root.
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true

# It reads its key, and the machine's files are not its to change.
ProtectSystem=strict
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
	systemctl daemon-reload
	systemctl enable "$SERVICE" > /dev/null 2>&1 || fail "the service could not be made to start with the machine"
	# What an earlier one did, restarts counted against it, is forgotten.
	systemctl reset-failed "$SERVICE" > /dev/null 2>&1 || true
	systemctl restart "$SERVICE" || true

	# It has started if it is still there after a moment, and was not
	# started a second time.
	sleep 3
	again=$(systemctl show -p NRestarts "$SERVICE" 2> /dev/null | sed 's/.*=//')
	if ! systemctl is-active --quiet "$SERVICE" || [ "${again:-0}" != 0 ]; then
		journalctl -u "$SERVICE" -n 20 --no-pager >&2 || true
		if [ -n "$was" ]; then
			install -m 0755 "$work/was-program" "$BIN.new"
			mv -f "$BIN.new" "$BIN"
			cp -p "$work/was-unit" "$UNIT"
			systemctl daemon-reload
			systemctl reset-failed "$SERVICE" > /dev/null 2>&1 || true
			systemctl restart "$SERVICE" || true
			fail "the new novra-server did not stay up (what it said is above); the one that ran before is back"
		fi
		systemctl disable --now "$SERVICE" > /dev/null 2>&1 || true
		fail "novra-server did not stay up; what it said is above"
	fi

	# The zone's name server is a name beside the zone, not inside it.
	first=${zone%%.*}
	parent=${zone#*.}
	case "$parent" in
	*.*) ns=ns-$first.$parent ;;
	*) ns= ;;
	esac
	private=
	case "$address" in
	10.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].* | 169.254.* | \
		100.6[4-9].* | 100.[7-9][0-9].* | 100.1[01][0-9].* | 100.12[0-7].*) private=yes ;;
	esac

	say
	say "$is"
	if [ -n "$was" ]; then
		say "It takes the place of: $was"
	fi
	say "It runs as the service $SERVICE for the zone $zone, and answers DNS on $listen."
	say
	say "What is left to do:"
	say
	say "1. Open port 53, for UDP and for TCP, to this machine: in its own firewall"
	say "   if it has one, and at the provider if that filters."
	if command -v ufw > /dev/null 2>&1 && ufw status 2> /dev/null | grep -q '^Status: active'; then
		say "   This machine's firewall is ufw:  ufw allow 53"
	elif systemctl is-active --quiet firewalld 2> /dev/null; then
		say "   This machine's firewall is firewalld:"
		say "     firewall-cmd --permanent --add-service=dns && firewall-cmd --reload"
	fi
	say
	say "2. Where the DNS of the domain is kept, make two records:"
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
	if [ -n "$private" ]; then
		say "   $address is an address of a private network. The A record takes the"
		say "   address the world reaches this machine by, which the provider shows."
		say
	fi
	if [ -n "$link" ]; then
		say "3. Give people this link. They paste it into the app, or give it to"
		say "   \`novra connect\`:"
		say
		say "     $link"
		say
		say "   It sends their queries through $through. People inside a censored"
		say "   network need the resolvers that answer there; a link with others:"
		say "     novra-server link -zone $zone -key $KEY -resolver ADDRESS"
	else
		say "3. Make the link people connect with, for the protocol and the mode this"
		say "   server was given (\`novra-server help\` says how):"
		say "     novra-server link -zone $zone -key $KEY -resolver ADDRESS ..."
	fi
	say
	say "The key is $KEY. Keep a copy of it: the links people"
	say "have work only with a server that has this key. What the server does:"
	say "  journalctl -u $SERVICE -f"
}

# Nothing runs before the whole script has arrived.
main "$@"
