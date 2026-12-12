#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Runs scripts/test-distro.sh in a container of IMAGE, as a machine of that
# kind: Alpine as it is (the test starts OpenRC itself), and Debian, Ubuntu
# or Fedora with systemd added and running. Run in the repository, with the
# program built in bin/, where Docker runs:
#
#   sh scripts/test-in-container.sh debian:12
set -eu

image=${1:?an image: debian:12, fedora:41, alpine:3.21}
case "$image" in
alpine*)
	exec docker run --rm --privileged -v "$PWD:/src" -w /src "$image" sh scripts/test-distro.sh
	;;
debian* | ubuntu*) add='apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends systemd systemd-sysv dbus procps ca-certificates && rm -rf /var/lib/apt/lists/*' ;;
fedora* | rockylinux* | almalinux*) add='dnf install -y -q systemd procps-ng && dnf clean all' ;;
*)
	echo "no way known here to run $image with systemd" >&2
	exit 1
	;;
esac
tag=novra-systemd-$(printf '%s' "$image" | tr -c 'a-z0-9' -)
printf 'FROM %s\nRUN %s\nSTOPSIGNAL SIGRTMIN+3\nCMD ["/sbin/init"]\n' "$image" "$add" | docker build -q -t "$tag" - > /dev/null
name=novra-machine-$$
docker run -d --name "$name" --privileged --cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw \
	--tmpfs /run --tmpfs /run/lock -v "$PWD:/src" "$tag" > /dev/null
trap 'docker rm -f "$name" > /dev/null 2>&1 || true' EXIT
tries=0
until docker exec "$name" systemctl is-system-running 2> /dev/null | grep -qE '^(running|degraded)$'; do
	tries=$((tries + 1))
	[ $tries -lt 60 ] || { echo "systemd did not come up in the container" >&2; exit 1; }
	sleep 1
done
docker exec -w /src "$name" sh scripts/test-distro.sh
