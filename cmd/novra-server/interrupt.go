// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"io"
)

// untilInterrupted lets the first Ctrl+C (or SIGTERM) end ctx, so that what
// runs can close as it should; after it, the signals have their own effect
// again, and a second Ctrl+C ends the program at once.
func untilInterrupted(ctx context.Context, stop context.CancelFunc) {
	<-ctx.Done()
	stop()
}

// lineFrom reads a line, or gives up when ctx ends: a read from a terminal
// cannot be called off, and Ctrl+C, which only ends ctx, would otherwise
// leave the program waiting for a line. The read left behind ends with the
// program.
func lineFrom(ctx context.Context, r *bufio.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	type read struct {
		line string
		err  error
	}
	got := make(chan read, 1)
	go func() {
		line, err := r.ReadString('\n')
		got <- read{line, err}
	}()
	select {
	case g := <-got:
		return g.line, g.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// allFrom reads r to its end, or gives up when ctx ends, as lineFrom does.
func allFrom(ctx context.Context, r io.Reader) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type read struct {
		data []byte
		err  error
	}
	got := make(chan read, 1)
	go func() {
		data, err := io.ReadAll(r)
		got <- read{data, err}
	}()
	select {
	case g := <-got:
		return g.data, g.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
