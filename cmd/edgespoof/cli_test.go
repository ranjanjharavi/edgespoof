package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

func TestParseCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want command
	}{
		{"no args shows help", nil, command{name: "help"}},
		{"long help flag", []string{"--help"}, command{name: "help"}},
		{"short help flag", []string{"-h"}, command{name: "help"}},
		{"help flag after command", []string{"set", "-h"}, command{name: "help"}},
		{"version flag", []string{"--version"}, command{name: "version"}},
		{"command ignores case", []string{"LIST"}, command{name: "list"}},
		{"ls alias", []string{"ls"}, command{name: "list"}},
		{"rm alias", []string{"rm", "example.com"}, command{name: "unset", domain: "example.com"}},
		{"resolve", []string{"resolve", "example.com"}, command{name: "resolve", domain: "example.com"}},
		{"refresh", []string{"refresh"}, command{name: "refresh"}},
		{"domain gets normalized", []string{"resolve", "Example.COM."}, command{name: "resolve", domain: "example.com"}},
		{"flags after domain", []string{"set", "example.com", "-s", "--v4-only"}, command{name: "set", domain: "example.com", staging: true, v4Only: true}},
		{"flags before domain", []string{"set", "--staging", "example.com"}, command{name: "set", domain: "example.com", staging: true}},
		{"double dash ends flags", []string{"resolve", "--", "example.com"}, command{name: "resolve", domain: "example.com"}},
		{"manual ips", []string{"set", "myapp.test", "--ip", "127.0.0.1", "--ip", "::1"}, command{name: "set", domain: "myapp.test", ips: manualIPs{ipv4: "127.0.0.1", ipv6: "::1"}}},
		{"ip equals form before domain", []string{"set", "--ip=2606:4700:0:0:0:0:0:1", "example.com"}, command{name: "set", domain: "example.com", ips: manualIPs{ipv6: "2606:4700::1"}}},
		{"ip unmaps IPv4-mapped IPv6", []string{"set", "example.com", "-ip", "::ffff:10.0.0.1"}, command{name: "set", domain: "example.com", ips: manualIPs{ipv4: "10.0.0.1"}}},
		{"local shorthand", []string{"set", "--local", "myapp.test"}, command{name: "set", domain: "myapp.test", ips: manualIPs{ipv4: "127.0.0.1", ipv6: "::1"}}},
		{"doctor", []string{"doctor"}, command{name: "doctor"}},
		{"zsh completion", []string{"completion", "zsh"}, command{name: "completion"}},
		{"hidden domains command", []string{"__domains"}, command{name: "__domains"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCommand(tt.args)
			if err != nil {
				t.Fatalf("parseCommand(%q) error: %v", tt.args, err)
			}
			if got != tt.want {
				t.Errorf("parseCommand(%q) = %+v, want %+v", tt.args, got, tt.want)
			}
		})
	}
}

func TestParseCommandErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"unknown command", []string{"pin", "example.com"}, "unknown command"},
		{"missing domain", []string{"set"}, "missing domain"},
		{"two domains", []string{"set", "a.com", "b.com"}, "exactly one domain"},
		{"argument on list", []string{"list", "extra"}, "accepts no arguments"},
		{"argument on version", []string{"version", "extra"}, "accepts no arguments"},
		{"argument on refresh", []string{"refresh", "example.com"}, "accepts no arguments"},
		{"argument on doctor", []string{"doctor", "/etc/hosts"}, "accepts no arguments"},
		{"staging flag on refresh", []string{"refresh", "-s"}, "flag provided but not defined"},
		{"unknown flag", []string{"resolve", "example.com", "--fast"}, "flag provided but not defined"},
		{"staging flag on unset", []string{"unset", "example.com", "-s"}, "flag provided but not defined"},
		{"invalid domain", []string{"set", "bad_name.com"}, "invalid character"},
		{"dash domain after double dash", []string{"resolve", "--", "-x.com"}, "must not start or end"},
		{"ip not an address", []string{"set", "example.com", "--ip", "nope"}, "not an IP address"},
		{"two IPv4 addresses", []string{"set", "example.com", "--ip", "1.1.1.1", "--ip", "2.2.2.2"}, "only one IPv4"},
		{"two IPv6 addresses", []string{"set", "example.com", "--ip", "::1", "--ip", "::2"}, "only one IPv6"},
		{"zoned ip", []string{"set", "example.com", "--ip", "fe80::1%en0"}, "zoned"},
		{"ip without value", []string{"set", "example.com", "--ip"}, "flag needs an argument"},
		{"ip with staging", []string{"set", "example.com", "--ip", "1.1.1.1", "-s"}, "cannot be combined"},
		{"ip with v4-only", []string{"set", "--v4-only", "example.com", "--ip", "1.1.1.1"}, "cannot be combined"},
		{"ip on resolve", []string{"resolve", "example.com", "--ip", "1.1.1.1"}, "flag provided but not defined"},
		{"local with ip", []string{"set", "myapp.test", "--local", "--ip", "10.0.0.1"}, "--local cannot be combined with --ip"},
		{"local with staging", []string{"set", "myapp.test", "--local", "-s"}, "cannot be combined with --staging"},
		{"local on unset", []string{"unset", "myapp.test", "--local"}, "flag provided but not defined"},
		{"completion without shell", []string{"completion"}, "needs one shell"},
		{"completion with two shells", []string{"completion", "zsh", "bash"}, "needs one shell"},
		{"completion unsupported shell", []string{"completion", "fish"}, "unsupported shell"},
		{"argument on hidden domains", []string{"__domains", "extra"}, "accepts no arguments"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseCommand(tt.args)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("parseCommand(%q) error = %v, want error containing %q", tt.args, err, tt.wantErr)
			}
		})
	}
}

// Root check must run before any lookup or write.
// EDGESPOOF_HOSTS_PATH=/etc/hosts still counts as the system file
func TestRunRequiresRootForSystemHosts(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root. Test would touch /etc/hosts")
	}
	// No dig. A skipped root check fails with "dig not found" instead
	t.Setenv("PATH", t.TempDir())

	commands := [][]string{
		{"set", "example.com"},
		{"rm", "example.com"},
		{"unset", "example.com"},
		{"refresh"},
		{"clear"},
	}
	for _, hostsPath := range []string{"", hosts.DefaultHostsPath} {
		t.Setenv("EDGESPOOF_HOSTS_PATH", hostsPath)

		for _, args := range commands {
			err := run(args)
			if err == nil || !strings.Contains(err.Error(), "requires root privileges") {
				t.Errorf("EDGESPOOF_HOSTS_PATH=%q run(%q) error = %v, want root privileges error", hostsPath, args, err)
			}
		}
	}
}

func TestRunCustomHostsSkipsRootCheck(t *testing.T) {
	const original = "127.0.0.1 localhost\n"
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDGESPOOF_HOSTS_PATH", path)

	commands := [][]string{
		{"unset", "example.com"},
		{"refresh"},
		{"clear"},
		{"list"},
		{"doctor"},
	}
	for _, args := range commands {
		if err := run(args); err != nil {
			t.Errorf("run(%q) error: %v", args, err)
		}
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != original {
		t.Errorf("hosts file = %q, want %q", content, original)
	}
}
