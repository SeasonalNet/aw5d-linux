package main

import (
	"os"
	"strings"
	"testing"
)

// TestInstallShEmbedsPackagingFiles guards against drift between the packaging
// files embedded in install.sh and the canonical copies in packaging/. The
// installer embeds them so it can run standalone from a forge, but packaging/
// remains the human-editable source of truth.
func TestInstallShEmbedsPackagingFiles(t *testing.T) {
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatalf("read install.sh: %v", err)
	}

	cases := []struct {
		delimiter string
		path      string
	}{
		{"AW5D_EMBED_UDEV_RULES", "packaging/60-aw5d.rules"},
		{"AW5D_EMBED_SYSTEM_UNIT", "packaging/aw5d.service"},
		{"AW5D_EMBED_USER_UNIT", "packaging/aw5d-user.service"},
		{"AW5D_EMBED_SYSCONFIG", "packaging/aw5d.sysconfig"},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			want, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatalf("read %s: %v", tc.path, err)
			}
			got := extractHeredoc(t, string(script), tc.delimiter)
			if got != string(want) {
				t.Errorf("embedded %s does not match %s\ngot:\n%s\nwant:\n%s",
					tc.delimiter, tc.path, got, want)
			}
		})
	}
}

// extractHeredoc returns the body of the quoted heredoc opened with
// "<<'<delimiter>'" in script, i.e. everything up to the matching terminator
// line. It fails the test if either marker is missing.
func extractHeredoc(t *testing.T, script, delimiter string) string {
	t.Helper()

	opener := "<<'" + delimiter + "'"
	start := strings.Index(script, opener)
	if start < 0 {
		t.Fatalf("heredoc opener %q not found in install.sh", opener)
	}
	// Skip past the opener line to the start of the body.
	body := script[start+len(opener):]
	nl := strings.IndexByte(body, '\n')
	if nl < 0 {
		t.Fatalf("opener %q is not followed by a newline", opener)
	}
	body = body[nl+1:]

	terminator := delimiter + "\n"
	end := strings.Index(body, terminator)
	if end < 0 {
		t.Fatalf("heredoc terminator %q not found in install.sh", terminator)
	}
	return body[:end]
}
