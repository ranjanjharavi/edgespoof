package main

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

// Repeatable --ip value. One IPv4 and one IPv6 at most
type manualIPs struct {
	ipv4 string
	ipv6 string
}

// --local shorthand
var loopbackIPs = manualIPs{ipv4: "127.0.0.1", ipv6: "::1"}

// --local expands to loopback IPs. Manual pins skip DNS, so DNS flags make no sense
func applyManualFlags(cmd *command, local bool) error {
	if local && cmd.ips.isSet() {
		return errors.New("set: --local cannot be combined with --ip")
	}
	if local {
		cmd.ips = loopbackIPs
	}
	if cmd.ips.isSet() && (cmd.staging || cmd.v4Only) {
		return errors.New("set: --ip and --local cannot be combined with --staging or --v4-only")
	}
	return nil
}

func (m *manualIPs) isSet() bool {
	return m.ipv4 != "" || m.ipv6 != ""
}

func (m *manualIPs) String() string {
	var ips []string
	if m.ipv4 != "" {
		ips = append(ips, m.ipv4)
	}
	if m.ipv6 != "" {
		ips = append(ips, m.ipv6)
	}
	return strings.Join(ips, ", ")
}

// Same address rules as DNS answers: no zones, IPv4-mapped IPv6 becomes IPv4
func (m *manualIPs) Set(value string) error {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return errors.New("not an IP address")
	}
	if addr.Zone() != "" {
		return errors.New("zoned IPv6 addresses are not supported")
	}

	addr = addr.Unmap()
	if addr.Is4() {
		if m.ipv4 != "" {
			return errors.New("only one IPv4 address allowed")
		}
		m.ipv4 = addr.String()
		return nil
	}

	if m.ipv6 != "" {
		return errors.New("only one IPv6 address allowed")
	}
	m.ipv6 = addr.String()
	return nil
}

// No DNS lookup. The given addresses become the pin
func runManualSet(cmd command, mgr *hosts.Manager, customHosts bool) error {
	entry := hosts.Entry{
		Domain: cmd.domain,
		IPv4:   cmd.ips.ipv4,
		IPv6:   cmd.ips.ipv6,
		Mode:   hosts.ModeManual,
	}
	if err := mgr.Upsert(entry); err != nil {
		return fmt.Errorf("failed to update hosts file: %w", err)
	}

	message := fmt.Sprintf("Pinned %s to %s", cmd.domain, cmd.ips.String())
	reportHostsUpdate(message, customHosts)
	reportUnmanaged(mgr, cmd.domain)
	return nil
}
