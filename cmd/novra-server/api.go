// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"

	"github.com/iprodev/novracore/server"
)

// apiCmd says where the management API listens, or, with -listen, moves
// it there: for when something else has taken its port.
func apiCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("api")
	config := fs.String("config", server.DefaultFile, "")
	listen := fs.String("listen", "", "")
	if err := parse(fs, args); err != nil {
		return err
	}
	f, err := server.ReadFile(*config)
	if err != nil {
		return err
	}
	if f.API == nil {
		return errors.New("this server has no management API")
	}
	if *listen == "" {
		fmt.Fprintln(stdout, f.API.Listen)
		return nil
	}
	host, port, err := net.SplitHostPort(*listen)
	if n, perr := strconv.Atoi(port); err != nil || perr != nil || n < 1 || n > 65535 {
		return fmt.Errorf("%w: -listen %q: want an address and a port, 127.0.0.1:8091", errUsage, *listen)
	}
	if !f.API.TLS && host != "" && !isLoopback(host) {
		return fmt.Errorf("%w: -listen %q: the API without HTTPS stays on the loopback; novra-server panel puts it elsewhere, over HTTPS", errUsage, *listen)
	}
	if *listen == f.API.Listen {
		fmt.Fprintln(stdout, f.API.Listen)
		return nil
	}
	f.API.Listen = *listen
	if err := f.WriteFile(*config); err != nil {
		return err
	}
	fmt.Fprintln(stdout, f.API.Listen)
	fmt.Fprintln(stderr, restartNote)
	return nil
}
