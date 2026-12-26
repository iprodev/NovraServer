// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/iprodev/novracore/cli"
	"github.com/iprodev/novracore/server"
	"github.com/iprodev/novracore/sharelink"
)

// users is what the user commands do, through a running server's API or
// on its file.
type users interface {
	list(ctx context.Context) ([]server.UserView, error)
	show(ctx context.Context, name string) (server.UserView, error)
	add(ctx context.Context, req server.NewUserRequest) (server.UserView, error)
	change(ctx context.Context, name string, req server.ChangeUserRequest) (server.UserView, error)
	del(ctx context.Context, name string) error
}

// usersFor returns the users of the server whose file is at path: through
// its API where it answers, else in the file, saying so on note.
func usersFor(ctx context.Context, path string, note io.Writer) (users, error) {
	f, err := server.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := runningAPI(ctx, path, f)
	if err != nil {
		return nil, err
	}
	if c != nil {
		return c, nil
	}
	s, err := server.Open(path, nil)
	if err != nil {
		return nil, err
	}
	if f.API == nil {
		fmt.Fprintln(note, "novra-server: the file has no management API; if the server is running, reload it to take the change in (systemctl reload novra-server)")
	}
	return local{s}, nil
}

// runningAPI is the management API of the running server whose file, at
// path, is f; nil if it has none, or does not answer.
func runningAPI(ctx context.Context, path string, f *server.File) (*apiClient, error) {
	if f.API == nil {
		return nil, nil
	}
	c := &apiClient{base: apiBase(f.API.Listen), token: f.API.Token, http: &http.Client{Timeout: 30 * time.Second}}
	if f.API.TLS {
		// Over HTTPS, its certificate checked by its pin; where the
		// certificate cannot be read, the file is changed instead.
		pin, err := certPin(apiCertFile(path, f.API))
		if err != nil {
			return nil, nil
		}
		c.base, c.http = "https"+strings.TrimPrefix(c.base, "http"), pinnedClient(pin, 30*time.Second)
	}
	actx, cancel := context.WithTimeout(ctx, 3*time.Second)
	err := c.do(actx, http.MethodGet, "/api/status", nil, nil)
	cancel()
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, errNotRunning) {
		return nil, err
	}
	return nil, nil
}

// apiCertFile is the file of the management API's certificate: its own,
// or the one the file names.
func apiCertFile(config string, a *server.API) string {
	dir := filepath.Dir(config)
	if a.Certificate == "" {
		return filepath.Join(dir, server.APICertFile)
	}
	if filepath.IsAbs(a.Certificate) {
		return a.Certificate
	}
	return filepath.Join(dir, a.Certificate)
}

// errNotRunning is a server that does not answer on its API.
var errNotRunning = errors.New("the server is not running")

// apiClient asks a server's management API.
type apiClient struct {
	base, token string
	http        *http.Client
}

func (c *apiClient) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, context.DeadlineExceeded) {
			return errNotRunning
		}
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		switch {
		case !strings.HasPrefix(path, "/api/users"):
		case resp.StatusCode == http.StatusNotFound:
			return fmt.Errorf("%w: %s", server.ErrNoUser, e.Error)
		case resp.StatusCode == http.StatusConflict:
			return fmt.Errorf("%w: %s", server.ErrUserExists, e.Error)
		}
		return errors.New(e.Error)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *apiClient) list(ctx context.Context) ([]server.UserView, error) {
	var v []server.UserView
	return v, c.do(ctx, http.MethodGet, "/api/users", nil, &v)
}

func (c *apiClient) show(ctx context.Context, name string) (server.UserView, error) {
	var v server.UserView
	return v, c.do(ctx, http.MethodGet, "/api/users/"+url.PathEscape(name), nil, &v)
}

func (c *apiClient) add(ctx context.Context, req server.NewUserRequest) (server.UserView, error) {
	var v server.UserView
	return v, c.do(ctx, http.MethodPost, "/api/users", req, &v)
}

func (c *apiClient) change(ctx context.Context, name string, req server.ChangeUserRequest) (server.UserView, error) {
	var v server.UserView
	return v, c.do(ctx, http.MethodPatch, "/api/users/"+url.PathEscape(name), req, &v)
}

func (c *apiClient) del(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/users/"+url.PathEscape(name), nil, nil)
}

// local changes the users of a server that is not running, in its file
// and its state file.
type local struct{ s *server.Server }

func (l local) list(context.Context) ([]server.UserView, error) { return l.s.Users(), nil }

func (l local) show(_ context.Context, name string) (server.UserView, error) {
	return l.s.User(name)
}

func (l local) add(_ context.Context, req server.NewUserRequest) (server.UserView, error) {
	return l.s.AddUser(req)
}

func (l local) change(_ context.Context, name string, req server.ChangeUserRequest) (server.UserView, error) {
	v, err := l.s.ChangeUser(name, req)
	if err == nil && req.Reset {
		err = l.s.SaveState()
	}
	return v, err
}

func (l local) del(_ context.Context, name string) error { return l.s.DeleteUser(name) }

// userCmd runs the user commands.
func userCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return cli.Bad("user needs add, list, show, set or del")
	}
	sub, args := args[0], args[1:]
	flags := newFlags("user " + sub)
	config := flags.String("config", server.DefaultFile, "")
	var (
		quota, expires, note *string
		days                 *int
		qr, on, off, reset   *bool
		newKey               *bool
		devices              *int
	)
	switch sub {
	case "add", "set":
		quota = flags.String("quota", "", "")
		days = flags.Int("days", 0, "")
		expires = flags.String("expires", "", "")
		note = flags.String("note", "", "")
		devices = flags.Int("devices", 0, "")
	}
	switch sub {
	case "add", "show":
		qr = flags.Bool("qr", false, "")
	case "set":
		on = flags.Bool("on", false, "")
		off = flags.Bool("off", false, "")
		reset = flags.Bool("reset", false, "")
		newKey = flags.Bool("new-key", false, "")
	case "list", "del":
	default:
		return cli.Bad("there is no user command %q (want add, list, show, set or del)", sub)
	}
	want := 1
	if sub == "list" {
		want = 0
	}
	// The name may come first, as people write it: user add ali -quota 50GB.
	if want == 1 && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		args = append(append([]string(nil), args[1:]...), args[0])
	}
	if err := cli.Parse(flags, args, want, want, "NAME"); err != nil {
		return err
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	name := flags.Arg(0)
	// A panel manages the users here: said before a change, which goes on.
	if sub == "add" || sub == "set" || sub == "del" {
		if f, err := server.ReadFile(*config); err == nil && f.Panel != "" {
			fmt.Fprintf(stderr, "Note: %s manages this server's users. Change them there: a change made here\nto one of its customers is set back as the panel brings the servers in line.\n", f.Panel)
		}
	}

	u, err := usersFor(ctx, *config, stderr)
	if err != nil {
		return err
	}
	defer ownMade(*config)
	switch sub {
	case "list":
		views, err := u.list(ctx)
		if err != nil {
			return err
		}
		return printList(stdout, views)
	case "show":
		v, err := u.show(ctx, name)
		if err != nil {
			return err
		}
		return printUser(stdout, v, *qr)
	case "del":
		if err := u.del(ctx, name); err != nil {
			return err
		}
		_, err := fmt.Fprintf(stdout, "removed %s; their link no longer works\n", name)
		return err
	case "add":
		req := server.NewUserRequest{Name: name, Days: *days, Expires: *expires, Note: *note, Devices: *devices}
		if given["days"] && given["expires"] {
			return fmt.Errorf("%w: give -days or -expires, not both", errUsage)
		}
		if *quota != "" {
			q, err := server.ParseBytes(*quota)
			if err != nil {
				return fmt.Errorf("%w: -quota: %v", errUsage, err)
			}
			req.Quota = q
		}
		v, err := u.add(ctx, req)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "added %s\n", name)
		return printUser(stdout, v, *qr)
	}

	// set
	var req server.ChangeUserRequest
	if given["quota"] {
		q, err := server.ParseBytes(*quota)
		if err != nil {
			return fmt.Errorf("%w: -quota: %v", errUsage, err)
		}
		req.Quota = &q
	}
	if given["days"] && given["expires"] {
		return fmt.Errorf("%w: give -days or -expires, not both", errUsage)
	}
	if given["days"] {
		if *days <= 0 {
			return fmt.Errorf("%w: -days must be above zero", errUsage)
		}
		req.AddDays = *days
	}
	if given["expires"] {
		e := *expires
		if e == "never" {
			e = ""
		}
		req.Expires = &e
	}
	if *on && *off {
		return fmt.Errorf("%w: give -on or -off, not both", errUsage)
	}
	if *on || *off {
		d := *off
		req.Disabled = &d
	}
	if given["note"] {
		req.Note = note
	}
	if given["devices"] {
		req.Devices = devices
	}
	req.Reset, req.NewKey = *reset, *newKey
	if req == (server.ChangeUserRequest{}) {
		return fmt.Errorf("%w: nothing to change", errUsage)
	}
	v, err := u.change(ctx, name, req)
	if err != nil {
		return err
	}
	if req.NewKey {
		fmt.Fprintln(stdout, "the user has a new key: the old link no longer works, and this is the new one")
	}
	return printUser(stdout, v, false)
}

// amount says an amount of bytes as quotas are given: in powers of 1000.
func amount(n int64) string {
	switch {
	case n >= 1e12:
		return fmt.Sprintf("%.2f TB", float64(n)/1e12)
	case n >= 1e9:
		return fmt.Sprintf("%.2f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1f kB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d B", n)
}

func ends(v server.UserView) string {
	if v.ExpiresAt.IsZero() {
		return "never"
	}
	return v.ExpiresAt.Local().Format("2006-01-02 15:04")
}

func printList(w io.Writer, views []server.UserView) error {
	if len(views) == 0 {
		_, err := fmt.Fprintln(w, "no users yet: add one with novra-server user add NAME")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tUSED\tQUOTA\tENDS\tSTATE\tONLINE")
	for _, v := range views {
		quota := "none"
		if v.Quota > 0 {
			quota = amount(v.Quota)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", v.Name, amount(v.Used), quota, ends(v), v.State, online(v))
	}
	return tw.Flush()
}

// online says how many of a user's devices are connected, of how many
// may be, and over which ways.
func online(v server.UserView) string {
	s := fmt.Sprint(len(v.Online))
	if v.Devices > 0 {
		s += fmt.Sprintf("/%d", v.Devices)
	}
	var ways []string
	for _, o := range v.Online {
		for _, w := range o.Ways {
			if !slices.Contains(ways, w) {
				ways = append(ways, w)
			}
		}
	}
	if len(ways) > 0 {
		s += " (" + strings.Join(ways, ", ") + ")"
	}
	return s
}

func printUser(w io.Writer, v server.UserView, qr bool) error {
	fmt.Fprintf(w, "user:     %s (%s)\n", v.Name, v.State)
	used := amount(v.Used)
	if v.Quota > 0 {
		used += " of " + amount(v.Quota) + ", " + amount(max(v.Quota-v.Used, 0)) + " left"
	}
	fmt.Fprintf(w, "used:     %s (%s up, %s down)\n", used, amount(v.Up), amount(v.Down))
	fmt.Fprintf(w, "ends:     %s\n", ends(v))
	if v.Note != "" {
		fmt.Fprintf(w, "note:     %s\n", v.Note)
	}
	devices := "any number"
	if v.Devices > 0 {
		devices = fmt.Sprint(v.Devices)
	}
	fmt.Fprintf(w, "devices:  %s at once, %d connected\n", devices, len(v.Online))
	for _, o := range v.Online {
		fmt.Fprintf(w, "          %s over %s from %s, since %s\n", o.Device, strings.Join(o.Ways, ", "), strings.Join(o.From, ", "), o.Since.Local().Format("2006-01-02 15:04"))
	}
	if v.Link != "" {
		// Here it is for a person to copy or scan: the short one, half as long.
		link, err := sharelink.Short(v.Link)
		if err != nil {
			link = v.Link
		}
		fmt.Fprintf(w, "link:\n%s\n", link)
		if qr {
			fmt.Fprintln(w)
			if err := printQR(w, link); err != nil {
				return err
			}
			fmt.Fprintln(w, "If the code does not fit, turn the phone sideways or make the text smaller.")
		}
	} else {
		fmt.Fprintln(w, "link:     none yet: the server has no way in that is on (novra-server ways add TYPE)")
	}
	return nil
}
