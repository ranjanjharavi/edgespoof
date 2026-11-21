package doctor

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

// Clean on macOS and Linux
const healthyHosts = "127.0.0.1 localhost\n255.255.255.255 broadcasthost\n::1 localhost\n"

const pinnedBlock = hosts.FenceStart + "\n" +
	"5.6.7.8 example.com # edgespoof:target=|mode=manual|ts=2026-12-06T00:00:00Z\n" +
	hosts.FenceEnd + "\n"

func newTestManager(t *testing.T, content string, perm os.FileMode) *hosts.Manager {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	return hosts.NewManager(path)
}

type wantFinding struct {
	severity Severity
	line     int
	contains string
}

func (w wantFinding) matches(f Finding) bool {
	return f.Severity == w.severity && f.Line == w.line && strings.Contains(f.Message, w.contains)
}

func assertFindings(t *testing.T, got []Finding, want []wantFinding) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d findings, want %d\n got %+v", len(got), len(want), got)
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, w.matches) {
			t.Errorf("missing finding %+v\n got %+v", w, got)
		}
	}
}

func TestCheckContent(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		goos string
		want []wantFinding
	}{
		{"healthy macOS", healthyHosts, "darwin", nil},
		{"healthy Linux", healthyHosts, "linux", nil},
		{"empty on Linux", "", "linux", []wantFinding{
			{SeverityWarn, 0, `missing "127.0.0.1 localhost"`},
			{SeverityWarn, 0, `missing "::1 localhost"`},
		}},
		{"broadcasthost only on macOS", "127.0.0.1 localhost\n::1 localhost\n", "darwin", []wantFinding{
			{SeverityWarn, 0, `missing "255.255.255.255 broadcasthost"`},
		}},
		{"base lines ignore case and IP spelling", "127.0.0.1 LocalHost\n0:0:0:0:0:0:0:1 ip6-localhost localhost\n", "linux", nil},
		{"base line with trailing dot is another name", "127.0.0.1 localhost.\n::1 localhost\n", "linux", []wantFinding{
			{SeverityWarn, 0, `missing "127.0.0.1 localhost"`},
		}},
		{"invalid IP", healthyHosts + "300.1.1.1 bad.example\n", "linux", []wantFinding{
			{SeverityError, 4, `invalid IP "300.1.1.1"`},
		}},
		{"IP without hostname", healthyHosts + "10.0.0.1 # note\n", "linux", []wantFinding{
			{SeverityError, 4, "10.0.0.1 has no hostname"},
		}},
		{"bad hostname", healthyHosts + "10.0.0.1 good.test under_score.test\n", "linux", []wantFinding{
			{SeverityWarn, 4, "invalid character '_'"},
		}},
		{"conflicting IPv4", healthyHosts + "10.0.0.1 app.test\n# note\n10.0.0.2 App.Test\n", "linux", []wantFinding{
			{SeverityWarn, 4, "app.test maps to 2 IPv4 addresses: 10.0.0.1 (line 4), 10.0.0.2 (line 6)"},
		}},
		{"trailing dot is another name", healthyHosts + "10.0.0.1 app.test\n10.0.0.2 app.test.\n", "linux", nil},
		{"conflicting IPv6", healthyHosts + "fd00::1 app.test\nfd00::2 web.test app.test\n", "linux", []wantFinding{
			{SeverityWarn, 4, "app.test maps to 2 IPv6 addresses"},
		}},
		{"repeated IP and two families are fine", healthyHosts + "10.0.0.1 app.test\n10.0.0.1 app.test\nfd00::1 app.test\n", "linux", nil},
		{"localhost may have several IPv6", healthyHosts + "fe80::1%lo0 localhost\n", "darwin", nil},
		{"unmanaged line shadows pin", "1.2.3.4 example.com\n" + healthyHosts + pinnedBlock, "linux", []wantFinding{
			{SeverityWarn, 1, "example.com is pinned"},
		}},
		{"broken markers still check lines", healthyHosts + hosts.FenceStart + "\n300.1.1.1 bad.example\n", "linux", []wantFinding{
			{SeverityError, 0, "missing end marker"},
			{SeverityError, 5, `invalid IP "300.1.1.1"`},
		}},
		{".local without IPv6 on macOS", healthyHosts + "192.168.1.5 myapp.local\n", "darwin", []wantFinding{
			{SeverityWarn, 4, "myapp.local has no IPv6 entry"},
		}},
		{".local with IPv6 on macOS", healthyHosts + "192.168.1.5 myapp.local\n::1 myapp.local\n", "darwin", nil},
		{".local skipped on Linux", healthyHosts + "192.168.1.5 myapp.local\n", "linux", nil},
		{"CRLF line endings", strings.ReplaceAll(healthyHosts+"300.1.1.1 bad.example\n", "\n", "\r\n"), "linux", []wantFinding{
			{SeverityError, 4, `invalid IP "300.1.1.1"`},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertFindings(t, checkContent(tt.raw, tt.goos), tt.want)
		})
	}
}

// Only Mode and Sys get called
type fakeFileInfo struct {
	fs.FileInfo
	mode fs.FileMode
	uid  uint32
}

func (f fakeFileInfo) Mode() fs.FileMode { return f.mode }
func (f fakeFileInfo) Sys() any          { return &syscall.Stat_t{Uid: f.uid} }

func TestCheckFileInfo(t *testing.T) {
	tests := []struct {
		name string
		mode fs.FileMode
		uid  uint32
		want []wantFinding
	}{
		{"expected", 0644, 0, nil},
		{"read-only", 0444, 0, nil},
		{"world-writable", 0666, 0, []wantFinding{{SeverityError, 0, "mode 0666: any user can write"}}},
		{"group-writable", 0664, 0, []wantFinding{{SeverityWarn, 0, "mode 0664: group can write"}}},
		{"not world-readable", 0640, 0, []wantFinding{{SeverityWarn, 0, "mode 0640: other users cannot read"}}},
		{"not root", 0644, 501, []wantFinding{{SeverityWarn, 0, "owner uid 501"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := fakeFileInfo{mode: tt.mode, uid: tt.uid}
			assertFindings(t, checkFileInfo(info), tt.want)
		})
	}
}

// Custom paths skip mode and owner checks. Test files belong to the test user
func TestCheck(t *testing.T) {
	mgr := newTestManager(t, healthyHosts+"300.1.1.1 bad.example\n", 0666)
	leftover := filepath.Join(filepath.Dir(mgr.Path), ".hosts.edgespoof.123")
	if err := os.WriteFile(leftover, nil, 0600); err != nil {
		t.Fatal(err)
	}

	findings, err := Check(mgr)
	if err != nil {
		t.Fatalf("Check error: %v", err)
	}

	assertFindings(t, findings, []wantFinding{
		{SeverityWarn, 0, "leftover temp file " + leftover},
		{SeverityError, 4, "invalid IP"},
	})
	if findings[0].Line != 0 {
		t.Errorf("findings not sorted by line: %+v", findings)
	}
}

func TestCheckMissingFile(t *testing.T) {
	mgr := hosts.NewManager(filepath.Join(t.TempDir(), "missing"))
	if _, err := Check(mgr); err == nil {
		t.Error("Check on missing file: want error")
	}
}
