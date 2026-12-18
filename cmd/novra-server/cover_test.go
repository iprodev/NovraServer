// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/iprodev/novracore/server"
)

func TestCoverCommand(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if status, _, stderr := execute("init", "-config", config, "-address", "203.0.113.7", "-api", "off"); status != 0 {
		t.Fatalf("init: %d %s", status, stderr)
	}
	if status, out, _ := execute("cover", "-config", config); status != 0 || !strings.Contains(out, "No cover sites") {
		t.Errorf("show, none: %d %s", status, out)
	}
	status, out, stderr := execute("cover", "set", "https://Blog.example/", "https://shop.example", "-rotate", "days", "-days", "3", "-config", config)
	if status != 0 || !strings.Contains(out, "1. https://blog.example") || !strings.Contains(out, "every 3 days") {
		t.Fatalf("set: %d %s %s", status, out, stderr)
	}
	f, _ := server.ReadFile(config)
	if f.Cover == nil || len(f.Cover.Sites) != 2 || f.Cover.Rotate != server.RotateDays || f.Cover.Days != 3 {
		t.Fatalf("in the file: %+v", f.Cover)
	}
	if status, out, _ := execute("cover", "add", "https://news.example", "-config", config); status != 0 || !strings.Contains(out, "3. https://news.example") {
		t.Errorf("add: %d %s", status, out)
	}
	if status, out, _ := execute("cover", "del", "https://blog.example", "-config", config); status != 0 || strings.Contains(out, "blog.example") {
		t.Errorf("del: %d %s", status, out)
	}
	if status, out, _ := execute("cover", "rotate", "visit", "-config", config); status != 0 || !strings.Contains(out, "Each visitor gets one site") {
		t.Errorf("rotate visit: %d %s", status, out)
	}
	if f, _ := server.ReadFile(config); f.Cover.Rotate != server.RotateVisit || f.Cover.Days != 0 {
		t.Errorf("after rotate visit: %+v", f.Cover)
	}
	for _, bad := range [][]string{
		{"cover", "set", "https://a.example/blog"},
		{"cover", "set"},
		{"cover", "rotate", "hourly"},
		{"cover", "rotate", "name", "-days", "3"},
		{"cover", "del", "https://nowhere.example"},
		{"cover", "fly"},
	} {
		if status, _, _ := execute(append(bad, "-config", config)...); status != 2 {
			t.Errorf("%v: %d", bad, status)
		}
	}
	if status, out, _ := execute("cover", "show", "-json", "-config", config); status != 0 || !strings.Contains(out, `"rotate": "visit"`) {
		t.Errorf("show -json: %d %s", status, out)
	}
	if status, out, _ := execute("cover", "clear", "-config", config); status != 0 || !strings.Contains(out, "No cover sites") {
		t.Errorf("clear: %d %s", status, out)
	}
	if f, _ := server.ReadFile(config); f.Cover != nil {
		t.Errorf("after clear: %+v", f.Cover)
	}
}
