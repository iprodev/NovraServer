// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build !unix

package main

// sameOwner has nothing to do where files have no owners to give.
func sameOwner(path, like string) {}
