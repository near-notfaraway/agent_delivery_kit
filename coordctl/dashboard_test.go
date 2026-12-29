package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestDashboardReportsMissingRoot(t *testing.T) {
	var out, diagnostic bytes.Buffer
	code := run([]string{"dashboard", "--root", filepath.Join(t.TempDir(), "missing")}, &out, &diagnostic)
	if code != 1 || !strings.Contains(diagnostic.String(), "missing") || strings.Contains(diagnostic.String(), "unknown command") {
		t.Fatalf("missing dashboard root: exit %d, stderr %q", code, diagnostic.String())
	}
}
