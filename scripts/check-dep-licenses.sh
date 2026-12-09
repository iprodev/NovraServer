#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Fails if a module linked into novra-server has no licence file or is
# under a GPL-family licence. Novra itself is AGPL-3.0, but it only takes
# permissively licensed dependencies. Novra's own modules, the core this
# server is built on among them, are not dependencies in that sense.
set -eu

status=0
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./... | sort -u |
	while read -r path dir; do
		case "$path" in github.com/iprodev/*) continue ;; esac
		licence=$(find "$dir" -maxdepth 1 -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' \) | head -n 1)
		if [ -z "$licence" ]; then
			echo "no licence file: $path"
			echo bad > "${TMPDIR:-/tmp}/novra-licences.$$"
		elif grep -qiE 'GNU (LESSER |AFFERO |LIBRARY )?GENERAL PUBLIC LICENSE' "$licence"; then
			echo "GPL-family licence: $path"
			echo bad > "${TMPDIR:-/tmp}/novra-licences.$$"
		fi
	done
if [ -e "${TMPDIR:-/tmp}/novra-licences.$$" ]; then
	rm -f "${TMPDIR:-/tmp}/novra-licences.$$"
	status=1
fi
exit "$status"
