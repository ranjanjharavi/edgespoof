package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

// Custom hosts file plus an empty PATH. Any dig call fails with "dig not found"
func offlineHosts(t *testing.T, content string) *hosts.Manager {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EDGESPOOF_HOSTS_PATH", path)
	t.Setenv("PATH", t.TempDir())
	return hosts.NewManager(path)
}

func TestRunManualSetSkipsDNS(t *testing.T) {
	mgr := offlineHosts(t, "127.0.0.1 localhost\n")

	if err := run([]string{"set", "myapp.test", "--ip", "127.0.0.1", "--ip", "::1"}); err != nil {
		t.Fatalf("run(set --ip) error: %v", err)
	}

	entries, err := mgr.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("List returned %d entries, want 1", len(entries))
	}

	got := entries[0]
	if got.UpdatedAt == "" {
		t.Error("UpdatedAt is empty, want a timestamp")
	}
	got.UpdatedAt = ""
	want := hosts.Entry{Domain: "myapp.test", IPv4: "127.0.0.1", IPv6: "::1", Mode: hosts.ModeManual}
	if got != want {
		t.Errorf("entry = %+v, want %+v", got, want)
	}
}

func TestRunRefreshSkipsManualPins(t *testing.T) {
	content := "127.0.0.1 localhost\n" +
		hosts.FenceStart + "\n" +
		"127.0.0.1 myapp.test # edgespoof:target=|mode=manual|ts=2026-11-07T05:00:00Z\n" +
		hosts.FenceEnd + "\n"
	mgr := offlineHosts(t, content)

	if err := run([]string{"refresh"}); err != nil {
		t.Fatalf("run(refresh) error: %v", err)
	}

	got, err := os.ReadFile(mgr.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Errorf("hosts file changed\n got %q\nwant %q", got, content)
	}
}
