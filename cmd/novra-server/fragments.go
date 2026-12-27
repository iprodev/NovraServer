// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// fragmentsCmd shows, and changes, whether UDP datagrams may leave the server in
// fragments: through the running server where it answers, else in the file.
func fragmentsCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := newFlags("udp-fragmentation")
	config := flags.String("config", server.DefaultFile, "")
	if err := cli.Parse(flags, namesFirst(args, 1), 0, 1, "allow|never"); err != nil {
		return err
	}
	to := flags.Arg(0)
	if to != "" && to != server.UDPFragmentsAllow && to != server.UDPFragmentsNever {
		return fmt.Errorf("%w: allow or never", errUsage)
	}
	f, err := server.ReadFile(*config)
	if err != nil {
		return err
	}
	c, err := runningAPI(ctx, *config, f)
	if err != nil {
		return err
	}
	now := server.UDPFragmentation{UDPFragmentation: f.UDPFragmentation}
	switch {
	case c != nil && to != "":
		err = c.do(ctx, http.MethodPut, "/api/udp-fragmentation", server.UDPFragmentation{UDPFragmentation: to}, &now)
	case c != nil:
		err = c.do(ctx, http.MethodGet, "/api/udp-fragmentation", nil, &now)
	case to != "":
		if f.UDPFragmentation = to; to == server.UDPFragmentsAllow {
			f.UDPFragmentation = "" // so it is by itself
		}
		now.UDPFragmentation = to
		if err = f.WriteFile(*config); err == nil {
			fmt.Fprintln(stderr, "novra-server: written to the file; if the server is running, reload it to take the change in (systemctl reload novra-server)")
		}
	}
	if err != nil {
		return err
	}
	says := "UDP fragmentation: allowed. A datagram that is larger than the line takes leaves this server in fragments."
	if now.UDPFragmentation == server.UDPFragmentsNever {
		says = "UDP fragmentation: never. No fragment of UDP leaves this server; a datagram that is larger than the line takes is not sent."
	}
	_, err = fmt.Fprintln(stdout, says)
	return err
}
