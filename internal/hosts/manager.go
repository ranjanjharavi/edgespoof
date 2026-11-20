package hosts

import (
	"os"
	"strings"
	"time"
)

const DefaultHostsPath = "/etc/hosts"

type Manager struct {
	Path string
}

// Mode says where a pin got its IPs. Zero value is ModeEdge
type Mode int

const (
	ModeEdge Mode = iota
	ModeStaging
	ModeManual
)

func (m Mode) String() string {
	switch m {
	case ModeStaging:
		return "staging"
	case ModeManual:
		return "manual"
	default:
		return "edge"
	}
}

// Unknown values fall back to edge
func parseMode(value string) Mode {
	switch value {
	case "staging":
		return ModeStaging
	case "manual":
		return ModeManual
	default:
		return ModeEdge
	}
}

type Entry struct {
	Domain      string
	IPv4        string
	IPv6        string
	TargetCNAME string
	Mode        Mode
	V4Only      bool
	UpdatedAt   string
}

// Line is a hosts file line outside the managed block
type Line struct {
	Number int
	Text   string
}

// NewManager uses /etc/hosts when path is empty
func NewManager(path string) *Manager {
	if path == "" {
		path = DefaultHostsPath
	}

	return &Manager{Path: path}
}

// IsSystem reports whether m manages the OS hosts file.
// Root checks, DNS cache flushes, and file mode checks apply only then
func (m *Manager) IsSystem() bool {
	return m.Path == DefaultHostsPath
}

// List returns managed entries in file order
func (m *Manager) List() ([]Entry, error) {
	content, err := os.ReadFile(m.Path)
	if err != nil {
		return nil, err
	}

	sections, err := parseFileContent(string(content))
	if err != nil {
		return nil, err
	}
	return parseEntries(parseLines(sections.block)), nil
}

// Unmanaged returns lines outside the managed block that map domain.
// These lines can override a pin
func (m *Manager) Unmanaged(domain string) ([]Line, error) {
	content, err := os.ReadFile(m.Path)
	if err != nil {
		return nil, err
	}

	raw := string(content)
	if _, err := parseFileContent(raw); err != nil {
		return nil, err
	}
	return unmanagedLines(parseLines(raw), domain), nil
}

func upsertEntry(entries []Entry, incoming Entry) []Entry {
	if incoming.UpdatedAt == "" {
		incoming.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}

	for i, existing := range entries {
		if strings.EqualFold(existing.Domain, incoming.Domain) {
			entries[i] = incoming
			return entries
		}
	}

	return append(entries, incoming)
}

func removeEntry(entries []Entry, domain string) ([]Entry, bool) {
	var filtered []Entry
	removed := false

	for _, existing := range entries {
		if strings.EqualFold(existing.Domain, domain) {
			removed = true
			continue
		}
		filtered = append(filtered, existing)
	}

	return filtered, removed
}

// Upsert adds or updates domains inside the managed block. One write for all
func (m *Manager) Upsert(incoming ...Entry) error {
	_, err := m.update(func(entries []Entry) ([]Entry, bool) {
		for _, e := range incoming {
			entries = upsertEntry(entries, e)
		}
		return entries, true
	})

	return err
}

// Remove deletes a domain and reports whether it existed
func (m *Manager) Remove(domain string) (bool, error) {
	return m.update(func(entries []Entry) ([]Entry, bool) {
		return removeEntry(entries, domain)
	})
}

// Clear removes the managed block
func (m *Manager) Clear() error {
	_, err := m.update(func([]Entry) ([]Entry, bool) {
		return nil, true
	})

	return err
}

func (m *Manager) update(change func([]Entry) ([]Entry, bool)) (bool, error) {
	lock, err := m.lockFile()
	if err != nil {
		return false, err
	}
	defer lock.Close()

	content, err := os.ReadFile(m.Path)
	if err != nil {
		return false, err
	}
	sections, err := parseFileContent(string(content))
	if err != nil {
		return false, err
	}
	entries := parseEntries(parseLines(sections.block))
	entries, changed := change(entries)
	if !changed {
		return false, nil
	}

	updatedContent := formatFileContent(sections, entries)
	if updatedContent == string(content) {
		return true, nil
	}

	return true, m.writeAtomic(updatedContent)
}
