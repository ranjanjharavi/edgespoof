package hosts

import (
	"cmp"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/ranjanjharavi/edgespoof/internal/hostname"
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

// Finding is one doctor result. Line is 0 for file-wide findings
type Finding struct {
	Severity Severity
	Line     int
	Message  string
}

func finding(severity Severity, line int, format string, args ...any) Finding {
	return Finding{Severity: severity, Line: line, Message: fmt.Sprintf(format, args...)}
}

// Valid hosts line. Names are normalized. Invalid names are left out
type hostLine struct {
	number  int
	addr    netip.Addr
	names   []string
	managed bool
}

// Doctor checks the hosts file. Read-only: no lock, no root, no DNS lookups.
// File-wide findings come first, then findings by line
func (m *Manager) Doctor() ([]Finding, error) {
	content, err := os.ReadFile(m.Path)
	if err != nil {
		return nil, err
	}
	findings := checkContent(string(content), runtime.GOOS)

	// Custom hosts files are often user-owned test files
	if m.Path == DefaultHostsPath {
		info, err := os.Stat(m.Path)
		if err != nil {
			return nil, err
		}
		findings = append(findings, checkFileInfo(info)...)
	}

	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(m.Path), tempFilePattern))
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

func checkContent(raw, goos string) []Finding {
	var findings []Finding

	sections, err := parseFileContent(raw)
	if err != nil {
		findings = append(findings, finding(SeverityError, 0, "%v", err))
	} else {
		findings = append(findings, checkShadowedPins(raw, sections)...)
	}

	lines, lineFindings := scanLines(raw)
	findings = append(findings, lineFindings...)
	findings = append(findings, checkBaseLines(lines, goos)...)
	findings = append(findings, checkConflicts(lines)...)
	if goos == "darwin" {
		findings = append(findings, checkLocalNames(lines)...)
	}
	return findings
}

// Bad IPs, lines without names, and bad names become findings
func scanLines(raw string) ([]hostLine, []Finding) {
	var lines []hostLine
	var findings []Finding
	inBlock := false

	for i, text := range contentLines(raw) {
		number := i + 1
		switch strings.TrimSpace(text) {
		case FenceStart:
			inBlock = true
			continue
		case FenceEnd:
			inBlock = false
			continue
		}

		hostPart, _, _ := strings.Cut(text, "#")
		fields := strings.Fields(hostPart)
		if len(fields) == 0 {
			continue
		}

		addr, err := netip.ParseAddr(fields[0])
		if err != nil {
			findings = append(findings, finding(SeverityError, number, "invalid IP %q", fields[0]))
			continue
		}
		if len(fields) == 1 {
			findings = append(findings, finding(SeverityError, number, "%s has no hostname", fields[0]))
			continue
		}

		line := hostLine{number: number, addr: addr.Unmap(), managed: inBlock}
		for _, name := range fields[1:] {
			normalized, err := hostname.Normalize(name)
			if err != nil {
				findings = append(findings, finding(SeverityWarn, number, "%v", err))
				continue
			}
			line.names = append(line.names, normalized)
		}
		lines = append(lines, line)
	}
	return lines, findings
}

// Same check as set. Expects valid block markers
func checkShadowedPins(raw string, sections fileSections) []Finding {
	var findings []Finding
	for _, entry := range parseEntries(contentLines(sections.block)) {
		for _, line := range unmanagedLines(raw, entry.Domain) {
			findings = append(findings, finding(SeverityWarn, line.Number, "%s is pinned, but this line maps it outside the edgespoof block. It may override the pin", entry.Domain))
		}
	}
	return findings
}

// Many tools assume localhost resolves. macOS also expects broadcasthost
func checkBaseLines(lines []hostLine, goos string) []Finding {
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

func hasMapping(lines []hostLine, addr netip.Addr, name string) bool {
	for _, line := range lines {
		if line.addr == addr && slices.Contains(line.names, name) {
			return true
		}
	}
	return false
}

// Same name and family, different IPs. Only unmanaged lines.
// checkShadowedPins covers clashes with pins.
// localhost is skipped. Old macOS defaults map it to both ::1 and fe80::1%lo0
func checkConflicts(lines []hostLine) []Finding {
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
		if line.managed {
			continue
		}

		for _, name := range line.names {
			if name == "localhost" {
				continue
			}

			k := key{name: name, ipv6: line.addr.Is6()}
			sameAddr := func(u use) bool { return u.addr == line.addr }
			if slices.ContainsFunc(uses[k], sameAddr) {
				continue
			}
			if len(uses[k]) == 0 {
				order = append(order, k)
			}
			uses[k] = append(uses[k], use{addr: line.addr, line: line.number})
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
func checkLocalNames(lines []hostLine) []Finding {
	firstIPv4 := make(map[string]int)
	hasIPv6 := make(map[string]bool)
	var order []string

	for _, line := range lines {
		for _, name := range line.names {
			if !strings.HasSuffix(name, ".local") {
				continue
			}
			if line.addr.Is6() {
				hasIPv6[name] = true
				continue
			}
			if _, seen := firstIPv4[name]; !seen {
				firstIPv4[name] = line.number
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
