// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/iprodev/novracore/cli"
)

// serviceName is the server's service, under systemd or OpenRC.
const serviceName = "novra-server"

// logFile is where the service writes under OpenRC, which keeps no journal.
const logFile = "/var/log/novra-server.log"

// installerURL is where the installer of a release is: the latest, or
// the one named.
func installerURL(version string) string {
	if version == "" || version == "latest" {
		return installURL
	}
	return "https://github.com/iprodev/NovraServer/releases/download/" + version + "/install.sh"
}

// manager starts and stops the server's service, as systemd or OpenRC,
// whichever this machine runs, does it.
type manager struct {
	openrc bool
	// none: neither runs here.
	none bool
	run  func(name string, args ...string) error
}

func systemManager(stdout, stderr io.Writer) manager {
	m := manager{run: func(name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
		return cmd.Run()
	}}
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return m
	}
	if _, err := exec.LookPath("rc-service"); err == nil {
		m.openrc = true
		return m
	}
	m.none = true
	return m
}

// do starts, stops, restarts, reloads or shows the service, or has it
// start with the machine or not.
func (m manager) do(action string) error {
	if m.none {
		return fmt.Errorf("this machine runs neither systemd nor OpenRC: %s is not a service here", serviceName)
	}
	if m.openrc {
		switch action {
		case "enable":
			return m.run("rc-update", "add", serviceName, "default")
		case "disable":
			return m.run("rc-update", "del", serviceName, "default")
		}
		return m.run("rc-service", serviceName, action)
	}
	if action == "status" {
		return m.run("systemctl", "status", "--no-pager", "-l", serviceName)
	}
	return m.run("systemctl", action, serviceName)
}

// active says whether the service runs.
func (m manager) active() bool {
	if m.openrc {
		return exec.Command("rc-service", serviceName, "status").Run() == nil
	}
	return exec.Command("systemctl", "is-active", "--quiet", serviceName).Run() == nil
}

// log shows the last lines the service wrote, and with follow what it
// writes next.
func (m manager) log(lines int, follow bool) error {
	n := fmt.Sprint(lines)
	if m.openrc || m.none {
		args := []string{"-n", n}
		if follow {
			args = append(args, "-f")
		}
		return m.run("tail", append(args, logFile)...)
	}
	args := []string{"-u", serviceName, "-n", n, "--no-pager"}
	if follow {
		args = append(args, "-f")
	}
	return m.run("journalctl", args...)
}

// serviceCmd is novra-server start, stop, restart, reload, status, enable
// and disable.
func serviceCmd(action string, args []string, stdout, stderr io.Writer) error {
	flags := newFlags(action)
	if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
		return err
	}
	return systemManager(stdout, stderr).do(action)
}

// logCmd is novra-server log.
func logCmd(args []string, stdout, stderr io.Writer) error {
	flags := newFlags("log")
	lines := flags.Int("n", 50, "")
	follow := flags.Bool("f", false, "")
	if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
		return err
	}
	return systemManager(stdout, stderr).log(*lines, *follow)
}

var releaseVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// updateCmd brings the server to the latest release, or to the one named,
// by its installer; the key, the configuration and the users stay.
func updateCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := newFlags("update")
	if err := cli.Parse(flags, args, 0, 1, "[vX.Y.Z]"); err != nil {
		return err
	}
	version := flags.Arg(0)
	if version != "" && !releaseVersion.MatchString(version) {
		return cli.Bad("update takes a release, such as v0.30.0, or nothing for the latest")
	}
	extra := []string{"-yes"}
	if version != "" {
		extra = append(extra, "-version", version)
	}
	return runInstaller(ctx, version, extra, stdout, stderr)
}

// uninstallCmd removes the server by its installer; with -purge its key,
// configuration and users go too.
func uninstallCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := newFlags("uninstall")
	purge := flags.Bool("purge", false, "")
	yes := flags.Bool("yes", false, "")
	if err := cli.Parse(flags, args, 0, 0, ""); err != nil {
		return err
	}
	if !*yes {
		if !terminal(os.Stdin) {
			return cli.Bad("uninstall asks first; -yes removes without asking")
		}
		what := "Remove novra-server? Its key, configuration and users stay"
		if *purge {
			what = "Remove novra-server, with its key, its configuration and its users? Their links stop working for good"
		}
		fmt.Fprintf(stdout, "%s (y/n) [n]: ", what)
		line, _ := lineFrom(ctx, bufio.NewReader(stdin))
		if ctx.Err() != nil {
			fmt.Fprintln(stdout) // Ctrl+C: nothing is removed
		}
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(stdout, "Nothing is removed.")
			return nil
		}
	}
	extra := []string{"-uninstall"}
	if *purge {
		extra = append(extra, "-purge")
	}
	return runInstaller(ctx, "", extra, stdout, stderr)
}

// runInstaller fetches the installer of a release and runs it as root,
// with nothing to answer.
func runInstaller(ctx context.Context, version string, args []string, stdout, stderr io.Writer) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("this needs root: sudo novra-server %s", strings.Join(os.Args[1:], " "))
	}
	url := installerURL(version)
	dir, err := os.MkdirTemp("", "novra-server-install")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "install.sh")
	if err := download(ctx, url, script); err != nil {
		return fmt.Errorf("the installer could not be fetched from %s: %w", url, err)
	}
	cmd := exec.CommandContext(ctx, "sh", append([]string{script}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, stdout, stderr
	return cmd.Run()
}

func download(ctx context.Context, url, to string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", resp.Status)
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 4<<20)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
