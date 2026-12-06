package hosts

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// Line holds a slice. Compare field by field
func sameLine(a, b Line) bool {
	return a.Number == b.Number && a.Text == b.Text && a.IP == b.IP && a.Addr == b.Addr &&
		slices.Equal(a.Names, b.Names) && a.Comment == b.Comment && a.InBlock == b.InBlock
}

// Number and Text identify a line in expectations
type lineRef struct {
	Number int
	Text   string
}

func lineRefs(lines []Line) []lineRef {
	var refs []lineRef
	for _, line := range lines {
		refs = append(refs, lineRef{Number: line.Number, Text: line.Text})
	}
	return refs
}

func TestParseFileContent(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want fileSections
	}{
		{
			name: "empty file",
			raw:  "",
			want: fileSections{newline: "\n"},
		},
		{
			name: "no block",
			raw:  "127.0.0.1 localhost\n",
			want: fileSections{before: "127.0.0.1 localhost\n", newline: "\n"},
		},
		{
			name: "block between content",
			raw:  "127.0.0.1 localhost\n" + FenceStart + "\n1.2.3.4 example.com\n" + FenceEnd + "\n# after\n",
			want: fileSections{
				before:   "127.0.0.1 localhost\n",
				block:    "1.2.3.4 example.com\n",
				after:    "# after\n",
				newline:  "\n",
				hasBlock: true,
			},
		},
		{
			name: "crlf line endings",
			raw:  "127.0.0.1 localhost\r\n" + FenceStart + "\r\n1.2.3.4 example.com\r\n" + FenceEnd + "\r\n",
			want: fileSections{
				before:   "127.0.0.1 localhost\r\n",
				block:    "1.2.3.4 example.com\r\n",
				newline:  "\r\n",
				hasBlock: true,
			},
		},
		{
			name: "markers with surrounding whitespace",
			raw:  "  " + FenceStart + "  \n1.2.3.4 example.com\n\t" + FenceEnd + "\n",
			want: fileSections{
				block:    "1.2.3.4 example.com\n",
				newline:  "\n",
				hasBlock: true,
			},
		},
		{
			name: "end marker without final newline",
			raw:  FenceStart + "\n1.2.3.4 example.com\n" + FenceEnd,
			want: fileSections{
				block:    "1.2.3.4 example.com\n",
				newline:  "\n",
				hasBlock: true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFileContent(tt.raw)
			if err != nil {
				t.Fatalf("parseFileContent error: %v", err)
			}
			if got != tt.want {
				t.Errorf("parseFileContent(%q)\n got %+v\nwant %+v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestParseFileContentErrors(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr string
	}{
		{"duplicate start", FenceStart + "\n" + FenceStart + "\n" + FenceEnd + "\n", "duplicate start marker"},
		{"end before start", FenceEnd + "\n" + FenceStart + "\n", "end marker before start marker"},
		{"duplicate end", FenceStart + "\n" + FenceEnd + "\n" + FenceEnd + "\n", "duplicate end marker"},
		{"missing end", "127.0.0.1 localhost\n" + FenceStart + "\n1.2.3.4 example.com\n", "missing end marker"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseFileContent(tt.raw)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("parseFileContent error = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseLines(t *testing.T) {
	raw := "127.0.0.1\tLocalHost  # base\r\n" +
		"\r\n" +
		"# comment only\r\n" +
		"bad-ip Example.COM.\r\n" +
		FenceStart + "\r\n" +
		"::ffff:10.0.0.1 pinned.test # edgespoof:mode=manual\r\n" +
		FenceEnd + "\r\n" +
		"  10.0.0.2  \r\n"

	got := ParseLines(raw)
	want := []Line{
		{
			Number:  1,
			Text:    "127.0.0.1\tLocalHost  # base",
			IP:      "127.0.0.1",
			Addr:    netip.MustParseAddr("127.0.0.1"),
			Names:   []string{"localhost"},
			Comment: " base",
		},
		// Invalid IP keeps a zero Addr. Trailing dot stays
		{Number: 4, Text: "bad-ip Example.COM.", IP: "bad-ip", Names: []string{"example.com."}},
		// IPv4-mapped IPv6 becomes IPv4
		{
			Number:  6,
			Text:    "::ffff:10.0.0.1 pinned.test # edgespoof:mode=manual",
			IP:      "::ffff:10.0.0.1",
			Addr:    netip.MustParseAddr("10.0.0.1"),
			Names:   []string{"pinned.test"},
			Comment: " edgespoof:mode=manual",
			InBlock: true,
		},
		{Number: 8, Text: "10.0.0.2", IP: "10.0.0.2", Addr: netip.MustParseAddr("10.0.0.2")},
	}

	if !slices.EqualFunc(got, want, sameLine) {
		t.Errorf("ParseLines\n got %+v\nwant %+v", got, want)
	}
}

func TestValidateBlock(t *testing.T) {
	if err := ValidateBlock("127.0.0.1 localhost\n" + FenceStart + "\n" + FenceEnd + "\n"); err != nil {
		t.Errorf("ValidateBlock(valid block) error: %v", err)
	}
	if err := ValidateBlock(FenceStart + "\n"); err == nil || !strings.Contains(err.Error(), "missing end marker") {
		t.Errorf("ValidateBlock(no end marker) error = %v, want missing end marker", err)
	}
}

func TestParseEntries(t *testing.T) {
	lines := []string{
		"1.2.3.4 Example.com # edgespoof:target=e1.a.akamaiedge-staging.net|mode=staging|ts=2026-11-07T05:00:00Z",
		"2606:4700::1 example.com # edgespoof:target=e1.a.akamaiedge-staging.net|mode=staging|ts=2026-11-07T05:00:00Z",
		"",
		"# plain comment",
		"malformed-line",
		"5.6.7.8 other.com",
		"9.9.9.9 third.com # unrelated comment",
		"127.0.0.1 myapp.test # edgespoof:target=|mode=manual|ts=2026-11-07T05:00:00Z",
		"6.6.6.6 odd.com # edgespoof:mode=bogus",
	}
	want := []Entry{
		{
			Domain:      "example.com",
			IPv4:        "1.2.3.4",
			IPv6:        "2606:4700::1",
			TargetCNAME: "e1.a.akamaiedge-staging.net",
			Mode:        ModeStaging,
			UpdatedAt:   "2026-11-07T05:00:00Z",
		},
		{Domain: "other.com", IPv4: "5.6.7.8"},
		{Domain: "third.com", IPv4: "9.9.9.9"},
		{Domain: "myapp.test", IPv4: "127.0.0.1", Mode: ModeManual, UpdatedAt: "2026-11-07T05:00:00Z"},
		// Unknown mode falls back to edge
		{Domain: "odd.com", IPv4: "6.6.6.6"},
	}

	got := ParseEntries(ParseLines(strings.Join(lines, "\n")))
	if !slices.Equal(got, want) {
		t.Errorf("ParseEntries\n got %+v\nwant %+v", got, want)
	}
}

func TestUnmanagedLines(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []lineRef
	}{
		{
			name: "no match",
			raw:  "127.0.0.1 localhost\n",
			want: nil,
		},
		{
			name: "matches outside block only",
			raw: "127.0.0.1 localhost\n" +
				"1.1.1.1 Example.com\n" +
				"# 2.2.2.2 example.com\n" +
				"3.3.3.3 www.example.com\n" +
				"4.4.4.4 other.com # example.com\n" +
				FenceStart + "\n" +
				"5.5.5.5 example.com # edgespoof:target=e1.a.akamaiedge.net|mode=edge|ts=2026-11-07T05:00:00Z\n" +
				FenceEnd + "\n" +
				"  6.6.6.6\tfoo.com example.com  \n",
			want: []lineRef{
				{Number: 2, Text: "1.1.1.1 Example.com"},
				{Number: 9, Text: "6.6.6.6\tfoo.com example.com"},
			},
		},
		{
			name: "crlf line endings",
			raw:  "127.0.0.1 localhost\r\n::1 example.com\r\n",
			want: []lineRef{{Number: 2, Text: "::1 example.com"}},
		},
		{
			name: "trailing dot is another name",
			raw:  "1.1.1.1 example.com.\n",
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := UnmanagedLines(ParseLines(tt.raw), "example.com")
			if !slices.Equal(lineRefs(got), tt.want) {
				t.Errorf("UnmanagedLines\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestFormatFileContentRoundTrip(t *testing.T) {
	entries := []Entry{
		{
			Domain:      "example.com",
			IPv4:        "1.2.3.4",
			IPv6:        "2606:4700::1",
			TargetCNAME: "e1.a.akamaiedge.net",
			UpdatedAt:   "2026-11-07T05:00:00Z",
		},
		{
			Domain:      "staging.example.com",
			IPv4:        "5.6.7.8",
			TargetCNAME: "e2.a.akamaiedge-staging.net",
			Mode:        ModeStaging,
			V4Only:      true,
			UpdatedAt:   "2026-11-07T06:00:00Z",
		},
		{Domain: "v6.example.com", IPv6: "2606:4700::2"},
		{Domain: "myapp.test", IPv4: "127.0.0.1", IPv6: "::1", Mode: ModeManual},
	}
	original := "127.0.0.1 localhost\n"

	sections, err := parseFileContent(original)
	if err != nil {
		t.Fatal(err)
	}
	formatted := formatFileContent(sections, entries)

	reparsed, err := parseFileContent(formatted)
	if err != nil {
		t.Fatalf("formatted content does not parse: %v\n%s", err, formatted)
	}
	if reparsed.before != original {
		t.Errorf("content before block = %q, want %q", reparsed.before, original)
	}

	got := ParseEntries(ParseLines(reparsed.block))
	if !slices.Equal(got, entries) {
		t.Errorf("round trip entries\n got %+v\nwant %+v", got, entries)
	}

	if again := formatFileContent(reparsed, got); again != formatted {
		t.Errorf("second format changed content\nfirst:\n%s\nsecond:\n%s", formatted, again)
	}
}

func TestFormatFileContent(t *testing.T) {
	entry := Entry{Domain: "example.com", IPv4: "1.2.3.4"}

	t.Run("adds newline before block", func(t *testing.T) {
		sections, _ := parseFileContent("127.0.0.1 localhost")
		got := formatFileContent(sections, []Entry{entry})
		if !strings.HasPrefix(got, "127.0.0.1 localhost\n"+FenceStart+"\n") {
			t.Errorf("block not on its own line:\n%s", got)
		}
	})

	t.Run("v4only key only when set", func(t *testing.T) {
		sections, _ := parseFileContent("")
		got := formatFileContent(sections, []Entry{entry, {Domain: "v4.example.com", IPv4: "5.6.7.8", V4Only: true}})
		if strings.Count(got, "|v4only=true") != 1 {
			t.Errorf("want exactly one v4only key:\n%s", got)
		}
	})

	t.Run("no entries removes block", func(t *testing.T) {
		raw := "127.0.0.1 localhost\n" + FenceStart + "\n1.2.3.4 example.com\n" + FenceEnd + "\n# after\n"
		sections, _ := parseFileContent(raw)
		got := formatFileContent(sections, nil)
		want := "127.0.0.1 localhost\n# after\n"
		if got != want {
			t.Errorf("formatFileContent = %q, want %q", got, want)
		}
	})

	t.Run("keeps crlf line endings", func(t *testing.T) {
		sections, _ := parseFileContent("127.0.0.1 localhost\r\n")
		got := formatFileContent(sections, []Entry{entry})
		lineFeeds := strings.Count(got, "\n")
		crlfs := strings.Count(got, "\r\n")
		if lineFeeds != crlfs {
			t.Errorf("found %d line feeds but %d CRLFs:\n%q", lineFeeds, crlfs, got)
		}
	})
}
