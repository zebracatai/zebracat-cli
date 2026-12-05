package cmd

import (
	"os"
	"strings"
	"testing"
)

const (
	readmeStart = "<!-- commands:start (make readme-commands writes this block) -->\n"
	readmeEnd   = "<!-- commands:end -->"
)

// The README's Commands block is generated from the binary's own command list:
// a new command can't be missing from it. ZEBRACAT_UPDATE_README=1 (make
// readme-commands) rewrites the block instead of failing.
func TestReadmeCommandsBlock(t *testing.T) {
	const path = "../README.md"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(raw), "\r\n", "\n") // a Windows checkout
	start := strings.Index(doc, readmeStart)
	end := strings.Index(doc, readmeEnd)
	if start < 0 || end < start {
		t.Fatalf("README.md has no %q … %q markers", strings.TrimSpace(readmeStart), readmeEnd)
	}
	want := "```\n" + readmeCommands() + "```\n"
	got := doc[start+len(readmeStart) : end]
	if got == want {
		return
	}
	if os.Getenv("ZEBRACAT_UPDATE_README") == "1" {
		doc = doc[:start+len(readmeStart)] + want + doc[end:]
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("README.md's Commands block is out of date: run `make readme-commands`\n--- want\n%s--- got\n%s", want, got)
}
