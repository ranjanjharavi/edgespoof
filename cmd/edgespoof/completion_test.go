package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

func TestPrintPinnedDomains(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, []byte("127.0.0.1 localhost\n"), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := hosts.NewManager(path)
	err := mgr.Upsert(
		hosts.Entry{Domain: "example.com", IPv4: "203.0.113.10"},
		hosts.Entry{Domain: "myapp.test", IPv4: "127.0.0.1", Mode: hosts.ModeManual},
	)
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := printPinnedDomains(&out, mgr); err != nil {
		t.Fatalf("printPinnedDomains error: %v", err)
	}

	want := "example.com\nmyapp.test\n"
	if out.String() != want {
		t.Errorf("printPinnedDomains output = %q, want %q", out.String(), want)
	}
}

// Guards against drift. A new command in commands needs a completion entry
func TestCompletionListsAllCommands(t *testing.T) {
	for _, name := range commands {
		entry := "'" + name + ":"
		if !strings.Contains(zshCompletion, entry) {
			t.Errorf("completion.zsh has no %s entry for command %q", entry, name)
		}
	}

	if !strings.Contains(zshCompletion, " "+domainsCommand+" ") {
		t.Errorf("completion.zsh does not call hidden command %q", domainsCommand)
	}
}

func TestZshCompletionParses(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}

	cmd := exec.Command(zsh, "-n")
	cmd.Stdin = strings.NewReader(zshCompletion)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("zsh -n failed: %v\n%s", err, output)
	}
}
