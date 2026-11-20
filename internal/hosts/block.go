package hosts

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

const (
	FenceStart = "# --- EDGESPOOF START ---"
	FenceEnd   = "# --- EDGESPOOF END ---"
)

type fileSections struct {
	before   string
	block    string
	after    string
	newline  string
	hasBlock bool
}

func parseFileContent(raw string) (fileSections, error) {
	sections := fileSections{
		before:  raw,
		newline: lineEnding(raw),
	}

	blockStart := 0
	foundEnd := false
	offset := 0
	for _, line := range strings.SplitAfter(raw, "\n") {
		switch strings.TrimSpace(line) {
		case FenceStart:
			if sections.hasBlock {
				return fileSections{}, errors.New("invalid edgespoof block: duplicate start marker")
			}

			sections.before = raw[:offset]
			sections.newline = lineEnding(line)
			sections.hasBlock = true
			blockStart = offset + len(line)

		case FenceEnd:
			if !sections.hasBlock {
				return fileSections{}, errors.New("invalid edgespoof block: end marker before start marker")
			}
			if foundEnd {
				return fileSections{}, errors.New("invalid edgespoof block: duplicate end marker")
			}

			sections.block = raw[blockStart:offset]
			sections.after = raw[offset+len(line):]
			foundEnd = true
		}
		offset += len(line)
	}

	if sections.hasBlock && !foundEnd {
		return fileSections{}, errors.New("invalid edgespoof block: missing end marker")
	}

	return sections, nil
}

func lineEnding(raw string) string {
	newlineIndex := strings.IndexByte(raw, '\n')
	if newlineIndex > 0 && raw[newlineIndex-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

func contentLines(raw string) []string {
	if raw == "" {
		return nil
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	return strings.Split(normalized, "\n")
}

// hostsLine is a line with at least an IP field. Blank, comment, and marker lines are skipped
type hostsLine struct {
	number  int        // starts at 1
	text    string     // trimmed
	ip      string     // as written
	addr    netip.Addr // zero when ip is invalid. IPv4-mapped IPv6 becomes IPv4
	names   []string   // lowercase. Trailing dots stay: resolvers match names as written
	comment string     // text after the first '#'
	inBlock bool
}

// One parser for every hosts line reader. Marker lines toggle inBlock.
// Marker errors come from parseFileContent
func parseLines(raw string) []hostsLine {
	var lines []hostsLine
	inBlock := false

	for i, text := range contentLines(raw) {
		trimmed := strings.TrimSpace(text)
		switch trimmed {
		case FenceStart:
			inBlock = true
			continue
		case FenceEnd:
			inBlock = false
			continue
		}

		hostPart, comment, _ := strings.Cut(trimmed, "#")
		fields := strings.Fields(hostPart)
		if len(fields) == 0 {
			continue
		}

		// Invalid IPs keep a zero addr. doctor reports them
		addr, _ := netip.ParseAddr(fields[0])
		line := hostsLine{
			number:  i + 1,
			text:    trimmed,
			ip:      fields[0],
			addr:    addr.Unmap(),
			comment: comment,
			inBlock: inBlock,
		}
		for _, name := range fields[1:] {
			line.names = append(line.names, strings.ToLower(name))
		}
		lines = append(lines, line)
	}
	return lines
}

// Merge address families without changing domain order
func parseEntries(lines []hostsLine) []Entry {
	byDomain := make(map[string]*Entry)
	var order []string

	for _, line := range lines {
		if len(line.names) == 0 {
			continue
		}

		domain := line.names[0]
		ent, exists := byDomain[domain]
		if !exists {
			ent = &Entry{Domain: domain}
			byDomain[domain] = ent
			order = append(order, domain)
		}

		if strings.Contains(line.ip, ":") {
			ent.IPv6 = line.ip
		} else {
			ent.IPv4 = line.ip
		}

		parseCommentMetadata(line.comment, ent)
	}

	var result []Entry
	for _, domain := range order {
		result = append(result, *byDomain[domain])
	}
	return result
}

func parseCommentMetadata(rawComment string, ent *Entry) {
	meta := strings.TrimSpace(rawComment)
	meta, found := strings.CutPrefix(meta, "edgespoof:")
	if !found {
		return
	}

	for _, kv := range strings.Split(meta, "|") {
		key, value, found := strings.Cut(kv, "=")
		if !found {
			continue
		}

		switch key {
		case "target":
			ent.TargetCNAME = value
		case "mode":
			ent.Mode = parseMode(value)
		case "ts":
			ent.UpdatedAt = value
		case "v4only":
			ent.V4Only = value == "true"
		}
	}
}

// Lines outside the block that map domain. Aliases count. Expects valid block markers
func unmanagedLines(lines []hostsLine, domain string) []Line {
	domain = strings.ToLower(domain)

	var found []Line
	for _, line := range lines {
		if !line.inBlock && slices.Contains(line.names, domain) {
			found = append(found, Line{Number: line.number, Text: line.text})
		}
	}
	return found
}

func formatFileContent(sections fileSections, entries []Entry) string {
	if len(entries) == 0 {
		return sections.before + sections.after
	}

	var block strings.Builder
	block.WriteString(FenceStart)
	block.WriteString(sections.newline)

	for _, entry := range entries {
		meta := fmt.Sprintf(
			"# edgespoof:target=%s|mode=%s|ts=%s",
			entry.TargetCNAME,
			entry.Mode,
			entry.UpdatedAt,
		)
		// Written only when set. Older lines stay unchanged
		if entry.V4Only {
			meta += "|v4only=true"
		}

		if entry.IPv4 != "" {
			fmt.Fprintf(&block, "%-28s %-32s %s%s", entry.IPv4, entry.Domain, meta, sections.newline)
		}

		if entry.IPv6 != "" {
			fmt.Fprintf(&block, "%-28s %-32s %s%s", entry.IPv6, entry.Domain, meta, sections.newline)
		}
	}
	block.WriteString(FenceEnd)
	block.WriteString(sections.newline)

	before := sections.before
	if !sections.hasBlock && before != "" && !strings.HasSuffix(before, "\n") {
		before += sections.newline
	}
	return before + block.String() + sections.after
}
