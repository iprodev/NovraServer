// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
)

// coverOf reads the cover of the server whose file is at path, through its
// API where it answers (with how each site last answered), else from the
// file; and returns how to put a changed one back the same way.
func coverOf(ctx context.Context, path string, note io.Writer) (server.CoverView, func(server.Cover) error, error) {
	f, err := server.ReadFile(path)
	if err != nil {
		return server.CoverView{}, nil, err
	}
	c, err := runningAPI(ctx, path, f)
	if err != nil {
		return server.CoverView{}, nil, err
	}
	if c != nil {
		var v server.CoverView
		if err := c.do(ctx, http.MethodGet, "/api/cover", nil, &v); err != nil {
			return server.CoverView{}, nil, err
		}
		return v, func(cv server.Cover) error { return c.do(ctx, http.MethodPut, "/api/cover", cv, nil) }, nil
	}
	var v server.CoverView
	if f.Cover != nil {
		v.Cover = *f.Cover
	}
	return v, func(cv server.Cover) error {
		if err := cv.Validate(); err != nil {
			return err
		}
		cv.Normalize()
		f.Cover = &cv
		if len(cv.Sites) == 0 && cv.Rotate == "" {
			f.Cover = nil
		}
		if err := f.Validate(); err != nil {
			return err
		}
		if err := f.WriteFile(path); err != nil {
			return err
		}
		fmt.Fprintln(note, "novra-server: written to the file; if the server is running, reload it to take the change in (systemctl reload novra-server)")
		return nil
	}, nil
}

// coverCmd shows and changes the cover: the web sites shown as the
// server's own to whoever is not a user.
func coverCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"show"}, args...)
	}
	sub, args := args[0], args[1:]
	flags := newFlags("cover " + sub)
	config := flags.String("config", server.DefaultFile, "")
	change := func(edit func(c *server.Cover) error) error {
		v, put, err := coverOf(ctx, *config, stderr)
		if err != nil {
			return err
		}
		c := v.Cover
		if err := edit(&c); err != nil {
			return err
		}
		if err := c.Validate(); err != nil {
			return fmt.Errorf("%w: %v", errUsage, err)
		}
		if err := put(c); err != nil {
			return err
		}
		v, _, err = coverOf(ctx, *config, io.Discard)
		if err != nil {
			return err
		}
		return printCover(stdout, v)
	}
	switch sub {
	case "show":
		asJSON := flags.Bool("json", false, "")
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		v, _, err := coverOf(ctx, *config, stderr)
		if err != nil {
			return err
		}
		if *asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(v)
		}
		return printCover(stdout, v)
	case "set":
		rotate := flags.String("rotate", "", "")
		days := flags.Int("days", 0, "")
		if err := cli.Parse(flags, namesFirst(args, len(args)), 1, 20, "SITE..."); err != nil {
			return err
		}
		return change(func(c *server.Cover) error {
			c.Sites = flags.Args()
			if *rotate != "" {
				c.Rotate, c.Days = *rotate, 0
			}
			if *days != 0 {
				c.Days = *days
			}
			return nil
		})
	case "add", "del":
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, "SITE"); err != nil {
			return err
		}
		return change(func(c *server.Cover) error {
			site := strings.TrimRight(strings.TrimSpace(flags.Arg(0)), "/")
			i := slices.IndexFunc(c.Sites, func(s string) bool { return strings.EqualFold(s, site) })
			if sub == "add" {
				if i < 0 {
					c.Sites = append(c.Sites, site)
				}
				return nil
			}
			if i < 0 {
				return fmt.Errorf("%w: %s is not one of the sites", errUsage, site)
			}
			c.Sites = slices.Delete(c.Sites, i, i+1)
			return nil
		})
	case "rotate":
		days := flags.Int("days", 0, "")
		if err := cli.Parse(flags, namesFirst(args, 1), 1, 1, server.RotateName+"|"+server.RotateDays+"|"+server.RotateVisit); err != nil {
			return err
		}
		return change(func(c *server.Cover) error {
			c.Rotate, c.Days = flags.Arg(0), 0
			if c.Rotate == server.RotateDays {
				c.Days = *days
			} else if *days != 0 {
				return fmt.Errorf("%w: -days is for rotate %s", errUsage, server.RotateDays)
			}
			return nil
		})
	case "clear":
		if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
			return err
		}
		return change(func(c *server.Cover) error {
			*c = server.Cover{}
			return nil
		})
	}
	return fmt.Errorf("%w: cover show, set, add, del, rotate or clear", errUsage)
}

func printCover(w io.Writer, v server.CoverView) error {
	if len(v.Sites) == 0 {
		fmt.Fprintln(w, "No cover sites: whoever is not a user sees a page of the server's own, the same on every server.")
		return nil
	}
	fmt.Fprintln(w, "Shown as this server's own to whoever is not a user:")
	state := map[string]server.CoverSite{}
	for _, s := range v.State {
		state[s.Site] = s
	}
	for i, site := range v.Sites {
		line := fmt.Sprintf("  %d. %s", i+1, site)
		if s, ok := state[site]; ok && !s.At.IsZero() {
			if s.OK {
				line += "  answers"
			} else {
				line += "  does not answer: " + s.Error
			}
			if s.Origin != "" {
				line += " (leads to " + s.Origin + ")"
			}
		}
		fmt.Fprintln(w, line)
	}
	if len(v.Sites) > 1 {
		switch v.Rotate {
		case server.RotateDays:
			days := v.Days
			if days == 0 {
				days = 7
			}
			fmt.Fprintf(w, "Each name the server is reached by goes to the next site every %d days.\n", days)
		case server.RotateVisit:
			fmt.Fprintln(w, "Each visitor gets one site, for an hour.")
		default:
			fmt.Fprintln(w, "Each name the server is reached by keeps one site.")
		}
	}
	return nil
}
