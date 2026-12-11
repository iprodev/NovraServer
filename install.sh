#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Installs novra-server as a service on a Linux machine that runs systemd,
# with its configuration file and a first user, and says what is left to
# do: the ports to open, the DNS records, and the first user's link.
#
#   curl -fsSL https://github.com/iprodev/NovraServer/releases/latest/download/install.sh |
#     sudo sh -s -- -zone t.example.com
#
# Run again, it brings the program to the newest release and keeps the key,
# the configuration and the users. `sh install.sh -help` says the rest.
#
# It changes nothing but its own: the program in /usr/local/bin, its files
# in /etc/novra-server and /var/lib/novra-server, a system user to run as,
# and one systemd unit. It opens no port in any firewall and touches no
# other service's settings.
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
SERVICE=novra-server
RUNAS=novra-server

usage() {
	cat << EOF
usage: install.sh [-zone ZONE] [-name NAME] [options] [-- options for init]
       install.sh -uninstall [-purge]

Installs novra-server as a systemd service, or brings an installed one to
the newest release. The first time it writes the configuration file,
$CONFIG, with a way in over TLS on port 443, a way in over DNS
if a zone is given, and a first user, and prints that user's link. Run
again, it keeps the key, the configuration and the users.

  -zone ZONE        a way in over DNS, for the zone ZONE (t.example.com)
  -name NAME        the server's own name (example.com), asked for over TLS;
                    without it, clients reach TLS by this machine's address
  -no-tls           no way in over TLS
  -acme             a certificate from Let's Encrypt for -name, which must
                    point to this machine; without it the server makes one
                    of its own, and links carry its key
  -user NAME        the first user (user1 if not given)
  -resolver ADDR    a resolver for the DNS way's links; may be given more
                    than once (8.8.8.8 and 1.1.1.1 if not given)
  -version vX.Y.Z   the release to install (the latest if not given)
  -from URL         where the release's files are, if not on GitHub
  -binary FILE      install this file instead of fetching a release
  -listen ADDR      the address to answer DNS on (port 53; on the machine's
                    own address if a local resolver has the port on loopback)
  -tls-listen ADDR  the address to answer TLS on (:443)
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
  -panel PORT       let NovraPanel manage this server: its management API
                    over HTTPS on TCP port PORT (8090, say), and a line to
                    paste into the panel, printed at the end; also on a
                    server installed before
  -- ARGUMENTS      more for \`novra-server init\`, for example
                    -allow-ports 80,443

What shapes the configuration is used the first time only; after that,
change users with \`novra-server user\` and the rest in $CONFIG.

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
	systemctl disable --now "$SERVICE" > /dev/null 2>&1 || true
	rm -f "$UNIT" "$BIN" "$BIN.new"
	systemctl daemon-reload
	systemctl reset-failed "$SERVICE" > /dev/null 2>&1 || true
	if [ -z "$1" ]; then
		say "novra-server is removed. Its key, its configuration and what its users used are still in $DIR and $STATE; -uninstall -purge removes those too."
		return
	fi
	rm -rf "$DIR" "$STATE"
	# The user is removed if it is the one made here.
	if [ "$(getent passwd "$RUNAS" | cut -d: -f6)" = /nonexistent ]; then
		userdel "$RUNAS" > /dev/null 2>&1 || true
	fi
	say "novra-server is removed, with its key, its configuration and its user."
}

# The sockets that listen on a port (u: UDP, t: TCP), without the server's
# own: one address a line.
listening() {
	ss -H -l"$1"np "sport = :$2" 2> /dev/null | grep -v '"novra-server"' |
		awk -v port=":$2" '{ for (i = 1; i <= NF; i++) if (substr($i, length($i) - length(port) + 1) == port) { print $i; break } }'
}

main() {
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
	resolvers=
	extra=
	removing=
	purging=

	while [ $# -gt 0 ]; do
		case "$1" in
		-zone | -name | -user | -version | -from | -binary | -listen | -tls-listen | -resolver | -reality | -cdn | -quic-ports | -panel)
			[ $# -ge 2 ] || fail "$1 needs a value"
			case "$1" in
			-zone) zone=$2 ;;
			-name) name=$2 ;;
			-user) first=$2 ;;
			-version) version=$2 ;;
			-from) from=${2%/} ;;
			-binary) binary=$2 ;;
			-listen) listen=$2 ;;
			-tls-listen) tlslisten=$2 ;;
			-reality) reality=$2 ;;
			-cdn) cdn=$2 ;;
			-panel) panel=$2 ;;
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
		-no-tls)
			tls=
			shift
			;;
		-acme)
			acme=yes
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
	plain "the zone" "$zone"
	plain "the name" "$name"
	plain "the user" "$first"
	plain "the address to listen on" "$listen"
	plain "the address to listen on for TLS" "$tlslisten"
	plain "the version" "$version"
	plain "the real site" "$reality"
	plain "the CDN's name" "$cdn"
	plain "the QUIC ports" "$quicports"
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
	if [ -z "$removing" ]; then
		[ -z "$purging" ] || fail "-purge goes with -uninstall"
		[ -n "$tls$zone$reality$cdn$quic" ] || fail "with -no-tls a server needs another way in: -zone, -reality, -cdn or -quic (-help says more)"
		[ -z "$acme" ] || [ -n "$name" ] || fail "-acme needs -name, the name Let's Encrypt is to check"
		[ -n "$tls" ] || [ -z "$acme$name$tlslisten" ] || fail "-name, -acme and -tls-listen are for the way in over TLS, which -no-tls leaves out"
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
	"$BIN.new" help 2> /dev/null | grep -q 'novra-server init' ||
		fail "this release of novra-server has no configuration file ($is); install a newer one"

	# This machine's address on the network it reaches the world by.
	address=$(ip -4 route get 1.1.1.1 2> /dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n 1)

	# A server set up before the configuration file: its zone, from its
	# unit, and its key, which the links given out then hold.
	before=
	if [ ! -e "$CONFIG" ] && [ -e "$KEY" ]; then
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
		# TLS takes port 443 unless something else has it.
		if [ -n "$tls" ] && [ -z "$tlslisten" ]; then
			for at in $(listening t 443 | sort -u); do
				say "Port 443 is taken on this machine:" >&2
				ss -H -ltnp 'sport = :443' 2> /dev/null | sed 's/^/  /' >&2
				fail "something already answers on port 443 here, at $at; stop it, give another address with -tls-listen, or leave TLS out with -no-tls"
			done
			tlslisten=:443
		fi
		if [ -n "$tls$reality$quic" ] && [ -z "$name" ] && [ -z "$address" ]; then
			fail "this machine's address could not be found, which the links need; give the server's name with -name"
		fi
		# Reality takes 443 unless TLS has it, and then 8443.
		realitylisten=
		if [ -n "$reality" ]; then
			realitylisten=:443
			if [ -n "$tls" ]; then
				case "$tlslisten" in
				*:443) realitylisten=:8443 ;;
				esac
			fi
			for at in $(listening t "${realitylisten#:}" | sort -u); do
				fail "something already answers on port ${realitylisten#:} here, at $at, which reality would take; give another with -- -reality-listen ADDR"
			done
		fi
		if [ -n "$cdn" ]; then
			for at in $(listening t 80 | sort -u); do
				fail "something already answers on port 80 here, at $at, which the CDN's way would take; give another with -- -cdn-listen ADDR"
			done
		fi
		if [ -n "$quic" ]; then
			for at in $(listening u 443 | sort -u); do
				fail "something already answers on UDP port 443 here, at $at, which QUIC would take; give another with -- -quic-listen ADDR"
			done
		fi
	fi

	# The user the server runs as. Its directory: root's, where the server
	# may write its configuration back when its users are changed, and
	# read its keys.
	if ! id "$RUNAS" > /dev/null 2>&1; then
		useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin "$RUNAS"
	fi
	install -d -m 0770 -o root -g "$RUNAS" "$DIR"

	# The configuration, the first time: checked whole before anything
	# running is touched, as init writes nothing it would not run.
	made=
	if [ ! -e "$CONFIG" ]; then
		set -- init -config "$CONFIG" -user "$first"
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
		[ -z "$cdn" ] || set -- "$@" -cdn-host "$cdn" -cdn-listen :80
		if [ -n "$quic" ]; then
			set -- "$@" -quic -quic-listen :443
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
	elif [ -n "$zone$name$acme$listen$tlslisten$resolvers$extra$reality$cdn$quic" ] || [ -z "$tls" ] || [ "$first" != user1 ]; then
		say "The configuration $CONFIG is kept; what shapes it is used the first time only."
	fi
	chown "$RUNAS:$RUNAS" "$CONFIG"
	chmod 0600 "$CONFIG"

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
	for f in "$KEY" "$DIR/tls.crt" "$DIR/tls.key" "$DIR/api.crt" "$DIR/api.key"; do
		if [ -e "$f" ]; then
			chown "root:$RUNAS" "$f"
			chmod 0640 "$f"
		fi
	done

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
LimitNOFILE=65536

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

	# What the configuration says, as it now is.
	zone=$(sed -n 's/^ *"zone": "\([^"]*\)".*/\1/p' "$CONFIG" | head -n 1)
	dnsat=$(awk '/"type": "dns"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	tlsat=$(awk '/"type": "tls"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	grep -q '"type": "tls"' "$CONFIG" && tlsat=${tlsat:-:443}
	grep -q '"type": "dns"' "$CONFIG" && dnsat=${dnsat:-:53}
	realityat=$(awk '/"type": "reality"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	cdnat=$(awk '/"type": "cdn"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	quicat=$(awk '/"type": "quic"/ { d = 1 } d && /"listen"/ { gsub(/[",]/, ""); print $2; exit }' "$CONFIG")
	quichop=$(sed -n 's/^ *"ports": "\([^"]*\)".*/\1/p' "$CONFIG" | head -n 1)
	cdnhost=$(sed -n 's/^ *"host": "\([^"]*\)".*/\1/p' "$CONFIG" | head -n 1)
	grep -q '"type": "reality"' "$CONFIG" && realityat=${realityat:-:443}
	grep -q '"type": "cdn"' "$CONFIG" && cdnat=${cdnat:-:80}
	grep -q '"type": "quic"' "$CONFIG" && quicat=${quicat:-:443}

	# The zone's name server is a name beside the zone, not inside it.
	ns=
	if [ -n "$zone" ]; then
		label=${zone%%.*}
		parent=${zone#*.}
		case "$parent" in
		*.*) ns=ns-$label.$parent ;;
		esac
	fi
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
	say "It runs as the service $SERVICE, from $CONFIG."
	[ -z "$tlsat" ] || say "It answers TLS on $tlsat."
	[ -z "$realityat" ] || say "It answers reality on $realityat."
	[ -z "$cdnat" ] || say "It answers the CDN for $cdnhost on $cdnat."
	[ -z "$quicat" ] || say "It answers QUIC on UDP $quicat${quichop:+ and on UDP $quichop}."
	[ -z "$dnsat" ] || say "It answers DNS for the zone $zone on $dnsat."
	say
	say "What is left to do:"
	say
	ports=
	[ -z "$tlsat" ] || ports="TCP port ${tlsat##*:}"
	[ -z "$realityat" ] || ports="${ports:+$ports, }TCP port ${realityat##*:}"
	[ -z "$cdnat" ] || ports="${ports:+$ports, }TCP port ${cdnat##*:}"
	[ -z "$quicat" ] || ports="${ports:+$ports, }UDP port ${quicat##*:}${quichop:+ and UDP ports $quichop}"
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
		[ -z "$panel" ] || say "     ufw allow $panel/tcp"
		[ -z "$dnsat" ] || say "     ufw allow 53"
	elif systemctl is-active --quiet firewalld 2> /dev/null; then
		say "   This machine's firewall is firewalld:"
		[ -z "$tlsat" ] || say "     firewall-cmd --permanent --add-port=${tlsat##*:}/tcp"
		[ -z "$realityat" ] || say "     firewall-cmd --permanent --add-port=${realityat##*:}/tcp"
		[ -z "$cdnat" ] || say "     firewall-cmd --permanent --add-port=${cdnat##*:}/tcp"
		[ -z "$quicat" ] || say "     firewall-cmd --permanent --add-port=${quicat##*:}/udp"
		[ -z "$quichop" ] || say "     firewall-cmd --permanent --add-port=$quichop/udp"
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
		if [ -n "$private" ]; then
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
		say
		step=$((step + 1))
	fi
	if [ -n "$made" ]; then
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
	step=$((step + 1))
	if [ -n "$panel" ]; then
		say "$step. In NovraPanel, add this server with this line. It holds the key to"
		say "   the server's users: keep it to yourself."
		say
		sed 's/^/     /' "$work/panel"
		say
	fi
	say "More users:      novra-server user add NAME -quota 50GB -days 30"
	say "What they used:  novra-server user list"
	say "The key is $KEY. Keep a copy of it, and of"
	say "$CONFIG: the links people have work only with a server that"
	say "has this key. What the server does:"
	say "  journalctl -u $SERVICE -f"
}

# Nothing runs before the whole script has arrived.
main "$@"
