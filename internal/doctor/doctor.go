// Package doctor checks a hosts file for problems. Read-only: no lock, no root, no DNS lookups.
// Policy lives here: OS defaults, security, mDNS quirks. File format lives in package hosts
package doctor

import (
	"cmp"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/ranjanjharavi/edgespoof/internal/hostname"
	"github.com/ranjanjharavi/edgespoof/internal/hosts"
)

type Severity int

const (
	SeverityWarn Severity = iota
	SeverityError
)

func (s Severity) String() string {
	if s == SeverityError {
		return "error"
	}
	return "warn"
}

// Finding is one check result. Line is 0 for file-wide findings
type Finding struct {
	Severity Severity
	Line     int
	Message  string
}

func finding(severity Severity, line int, format string, args ...any) Finding {
	return Finding{Severity: severity, Line: line, Message: fmt.Sprintf(format, args...)}
}

// Check runs all checks on the hosts file of mgr.
// File-wide findings come first, then findings by line
func Check(mgr *hosts.Manager) ([]Finding, error) {
	content, err := os.ReadFile(mgr.Path)
	if err != nil {
		return nil, err
	}
	findings := checkContent(string(content), runtime.GOOS)

	// Custom hosts files are often user-owned test files
	if mgr.IsSystem() {
		info, err := os.Stat(mgr.Path)
		if err != nil {
			return nil, err
		}
		findings = append(findings, checkFileInfo(info)...)
	}

	leftovers, err := mgr.LeftoverTempFiles()
	if err != nil {
		return nil, err
	}
	for _, name := range leftovers {
		findings = append(findings, finding(SeverityWarn, 0, "leftover temp file %s from an interrupted write. Safe to delete", name))
	}

	slices.SortStableFunc(findings, func(a, b Finding) int {
		return cmp.Compare(a.Line, b.Line)
	})
	return findings, nil
}

// One parse. Each check reads the same lines
func checkContent(raw, goos string) []Finding {
	var findings []Finding
	lines := hosts.ParseLines(raw)

	if err := hosts.ValidateBlock(raw); err != nil {
		findings = append(findings, finding(SeverityError, 0, "%v", err))
	} else {
		findings = append(findings, checkShadowedPins(lines)...)
	}

	valid, lineFindings := validateLines(lines)
	findings = append(findings, lineFindings...)
	findings = append(findings, checkBaseLines(valid, goos)...)
	findings = append(findings, checkConflicts(valid)...)
	if goos == "darwin" {
		findings = append(findings, checkLocalNames(valid)...)
	}
	return findings
}

// Reports bad IPs, lines without names, and bad names.
// Returns lines with a valid IP and at least one name
func validateLines(lines []hosts.Line) ([]hosts.Line, []Finding) {
	var valid []hosts.Line
	var findings []Finding

	for _, line := range lines {
		if !line.Addr.IsValid() {
			findings = append(findings, finding(SeverityError, line.Number, "invalid IP %q", line.IP))
			continue
		}
		if len(line.Names) == 0 {
			findings = append(findings, finding(SeverityError, line.Number, "%s has no hostname", line.IP))
			continue
		}

		for _, name := range line.Names {
			if _, err := hostname.Normalize(name); err != nil {
				findings = append(findings, finding(SeverityWarn, line.Number, "%v", err))
			}
		}
		valid = append(valid, line)
	}
	return valid, findings
}

// Same check as set. Expects valid block markers
func checkShadowedPins(lines []hosts.Line) []Finding {
	var block []hosts.Line
	for _, line := range lines {
		if line.InBlock {
			block = append(block, line)
		}
	}

	var findings []Finding
	for _, entry := range hosts.ParseEntries(block) {
		for _, line := range hosts.UnmanagedLines(lines, entry.Domain) {
			findings = append(findings, finding(SeverityWarn, line.Number, "%s is pinned, but this line maps it outside the edgespoof block. It may override the pin", entry.Domain))
		}
	}
	return findings
}

// Many tools assume localhost resolves. macOS also expects broadcasthost
func checkBaseLines(lines []hosts.Line, goos string) []Finding {
	required := []string{"127.0.0.1 localhost", "::1 localhost"}
	if goos == "darwin" {
		required = append(required, "255.255.255.255 broadcasthost")
	}

	var findings []Finding
	for _, want := range required {
		ip, name, _ := strings.Cut(want, " ")
		if !hasMapping(lines, netip.MustParseAddr(ip), name) {
			findings = append(findings, finding(SeverityWarn, 0, "missing %q", want))
		}
	}
	return findings
}

func hasMapping(lines []hosts.Line, addr netip.Addr, name string) bool {
	for _, line := range lines {
		if line.Addr == addr && slices.Contains(line.Names, name) {
			return true
		}
	}
	return false
}

// Same name and family, different IPs. Only unmanaged lines.
// checkShadowedPins covers clashes with pins.
// localhost is skipped. Old macOS defaults map it to both ::1 and fe80::1%lo0
func checkConflicts(lines []hosts.Line) []Finding {
	type key struct {
		name string
		ipv6 bool
	}
	type use struct {
		addr netip.Addr
		line int
	}

	uses := make(map[key][]use)
	var order []key
	for _, line := range lines {
		if line.InBlock {
			continue
		}

		for _, name := range line.Names {
			if name == "localhost" {
				continue
			}

			k := key{name: name, ipv6: line.Addr.Is6()}
			sameAddr := func(u use) bool { return u.addr == line.Addr }
			if slices.ContainsFunc(uses[k], sameAddr) {
				continue
			}
			if len(uses[k]) == 0 {
				order = append(order, k)
			}
			uses[k] = append(uses[k], use{addr: line.Addr, line: line.Number})
		}
	}

	var findings []Finding
	for _, k := range order {
		if len(uses[k]) < 2 {
			continue
		}

		family := "IPv4"
		if k.ipv6 {
			family = "IPv6"
		}
		var parts []string
		for _, u := range uses[k] {
			parts = append(parts, fmt.Sprintf("%s (line %d)", u.addr, u.line))
		}
		first := uses[k][0].line
		findings = append(findings, finding(SeverityWarn, first, "%s maps to %d %s addresses: %s", k.name, len(uses[k]), family, strings.Join(parts, ", ")))
	}
	return findings
}

// macOS asks mDNS for a missing address family of .local names. Lookups stall for seconds
func checkLocalNames(lines []hosts.Line) []Finding {
	firstIPv4 := make(map[string]int)
	hasIPv6 := make(map[string]bool)
	var order []string

	for _, line := range lines {
		for _, name := range line.Names {
			if !strings.HasSuffix(name, ".local") {
				continue
			}
			if line.Addr.Is6() {
				hasIPv6[name] = true
				continue
			}
			if _, seen := firstIPv4[name]; !seen {
				firstIPv4[name] = line.Number
				order = append(order, name)
			}
		}
	}

	var findings []Finding
	for _, name := range order {
		if hasIPv6[name] {
			continue
		}
		findings = append(findings, finding(SeverityWarn, firstIPv4[name], "%s has no IPv6 entry. macOS mDNS lookups can stall for seconds. Add an IPv6 line for it", name))
	}
	return findings
}

// Anyone who can write the hosts file can redirect any domain
func checkFileInfo(info fs.FileInfo) []Finding {
	var findings []Finding
	perm := info.Mode().Perm()

	if perm&0o002 != 0 {
		findings = append(findings, finding(SeverityError, 0, "mode %04o: any user can write the hosts file. Expected 0644", perm))
	} else if perm&0o020 != 0 {
		findings = append(findings, finding(SeverityWarn, 0, "mode %04o: group can write the hosts file. Expected 0644", perm))
	}
	if perm&0o004 == 0 {
		findings = append(findings, finding(SeverityWarn, 0, "mode %04o: other users cannot read the hosts file. Expected 0644", perm))
	}

	stat, ok := info.Sys().(*syscall.Stat_t)
	if ok && stat.Uid != 0 {
		findings = append(findings, finding(SeverityWarn, 0, "owner uid %d. Expected root", stat.Uid))
	}
	return findings
}
