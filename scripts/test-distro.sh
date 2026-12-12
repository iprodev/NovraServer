#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# The installer on another kind of Linux, run for real in a container that
# is there to try it (CI): Debian or Fedora with systemd running, or Alpine
# with OpenRC. What the machine lacks (iproute2, curl, useradd) is
# installed by it with the machine's own package manager, the server runs
# as a service and takes its ports below 1024 as its own user, its commands
# start, stop and show it, a second run keeps it, and it is removed. Run as
# root, in the repository, with the program built in bin/;
# scripts/test-in-container.sh IMAGE starts the container and runs it there.
#
# What check is given is run with eval, after the variables it names are
# set: single quotes are meant.
# shellcheck disable=SC2016,SC2034
set -eu

[ "$(id -u)" = 0 ] || { echo "run it as root" >&2; exit 1; }
[ ! -e /etc/novra-server ] || { echo "/etc/novra-server is here already: not a machine to try this on" >&2; exit 1; }

if [ -e /etc/alpine-release ]; then
	# A container has no OpenRC running: it is installed and told it
	# booted, with the network up, as a machine has it.
	apk add --no-cache -q openrc busybox-openrc
	mkdir -p /run/openrc
	touch /run/openrc/softlevel
	sed -i 's/^#*rc_provide=.*/rc_provide="loopback net"/' /etc/rc.conf
	openrc default > /dev/null 2>&1 || true
	manager=openrc
else
	[ -d /run/systemd/system ] || { echo "neither Alpine nor a machine that runs systemd" >&2; exit 1; }
	manager=systemd
fi

work=$(mktemp -d)
cleanup() {
	sh install.sh -uninstall -purge > /dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

check() {
	if ! eval "$2"; then
		echo "FAILED: $1" >&2
		novra-server log -n 30 >&2 || true
		exit 1
	fi
	echo "ok: $1"
}

missing=
for c in ss useradd; do
	command -v "$c" > /dev/null 2>&1 || missing="$missing $c"
done
echo "not here before the installer:${missing:- nothing}"
[ -n "$missing" ] || { echo "the machine has everything already: the test would not see it installed" >&2; exit 1; }

echo "— a first installation"
NOVRA_ADDRESS=127.0.0.1 sh install.sh -binary bin/novra-server -user hemn > "$work/out"
cat "$work/out"
check "what it lacked is installed" 'command -v ss && command -v useradd && { command -v curl || command -v wget; }'
check "it says it is a service of $manager" 'grep -q "It is a service of $manager." "$work/out"'
check "it printed a link for hemn" 'grep -q "Give hemn this link." "$work/out" && grep -qE "^ +novra://" "$work/out"'
check "it lists its commands" 'grep -q "novra-server uninstall" "$work/out"'
check "the service runs" 'novra-server status'
if [ "$manager" = systemd ]; then
	check "it starts with the machine" 'systemctl is-enabled --quiet novra-server'
	check "the watcher for updates runs" 'systemctl is-active --quiet novra-server-update.path'
else
	check "it starts with the machine" 'rc-update show default | grep -q novra-server'
	check "the watcher for updates runs" 'rc-service novra-server-update status'
fi
pid=$(pgrep -f "^/usr/local/bin/novra-server run" | head -n 1)
check "it runs as its own user" '[ "$(stat -c %U "/proc/$pid")" = novra-server ]'
check "its ways serve" 'novra-server ways | grep -q serving'
low=$(ss -H -lnup 'sport < :1024' 2> /dev/null | grep '"novra-server"' | head -n 1)
check "it has a port below 1024, as its own user (QUIC on UDP 443)" '[ -n "$low" ]'
check "the user is there" 'novra-server user list | grep -q "^hemn "'

echo "— its commands"
novra-server stop > /dev/null 2>&1
sleep 1
check "stop stops it" '! pgrep -f "^/usr/local/bin/novra-server run" > /dev/null'
novra-server start > /dev/null 2>&1
sleep 2
check "start starts it" 'pgrep -f "^/usr/local/bin/novra-server run" > /dev/null && novra-server ways | grep -q serving'
was=$(pgrep -f "^/usr/local/bin/novra-server run" | head -n 1)
novra-server reload > /dev/null 2>&1
sleep 1
check "reload has it read its file, still running" '[ "$(pgrep -f "^/usr/local/bin/novra-server run" | head -n 1)" = "$was" ]'
check "log shows what it wrote" 'novra-server log -n 20 | grep -q "level="'

echo "— a second run"
sh install.sh -binary bin/novra-server > "$work/out2"
check "it kept the configuration and the users" 'grep -q "is kept\|The users, and what each has used" "$work/out2" && novra-server user list | grep -q "^hemn "'
check "the service runs again" 'novra-server status'

echo "— removed"
sh install.sh -uninstall -purge
check "nothing is left" '[ ! -e /etc/novra-server ] && [ ! -e /usr/local/bin/novra-server ] && [ ! -e /etc/init.d/novra-server ] && [ ! -e /etc/systemd/system/novra-server.service ] && ! id novra-server > /dev/null 2>&1'
