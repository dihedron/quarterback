// Package docs holds the tests that keep the sidera Manual complete
// (.specs/sidera-docs.md §4): the manual is AsciiDoc in this directory, set
// as a PDF by aldvs through build.sh.
package docs

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dihedron/sidera/internal/command"
	"github.com/jessevdk/go-flags"
	"go.yaml.in/yaml/v3"
)

// manual is the text of the master and of every chapter it includes.
func manual(t *testing.T) string {
	t.Helper()
	master, err := os.ReadFile("manual.adoc")
	if err != nil {
		t.Fatal(err)
	}
	text := string(master)
	for _, m := range regexp.MustCompile(`(?m)^include::([^\[]+)\[`).FindAllStringSubmatch(text, -1) {
		b, err := os.ReadFile(filepath.FromSlash(m[1]))
		if err != nil {
			t.Fatalf("manual.adoc includes %s: %v", m[1], err)
		}
		text += "\n" + string(b)
	}
	// a Windows checkout may turn the line ends into CRLF
	return strings.ReplaceAll(text, "\r\n", "\n")
}

// Part I names every platform a release is built for, every package format
// and the checksum files, as .goreleaser.yaml makes them.
func TestSetupNamesTheRelease(t *testing.T) {
	b, err := os.ReadFile("../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var release struct {
		Builds []struct {
			Goos   []string `yaml:"goos"`
			Goarch []string `yaml:"goarch"`
		} `yaml:"builds"`
		Nfpms []struct {
			Formats []string `yaml:"formats"`
		} `yaml:"nfpms"`
		Checksum struct {
			Name string `yaml:"name_template"`
		} `yaml:"checksum"`
	}
	if err := yaml.Unmarshal(b, &release); err != nil {
		t.Fatal(err)
	}
	text := manual(t)
	want := []string{release.Checksum.Name, release.Checksum.Name + ".asc"}
	for _, b := range release.Builds {
		want = append(want, b.Goos...)
		want = append(want, b.Goarch...)
	}
	for _, n := range release.Nfpms {
		for _, f := range n.Formats {
			want = append(want, "."+f)
		}
	}
	if len(want) < 8 {
		t.Fatalf("too little read from .goreleaser.yaml: %v", want)
	}
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("the manual does not name %q, which a release has", w)
		}
	}
}

// code is what the manual shows as code: its listings and its `spans`.
func code(text string) string {
	var b strings.Builder
	in := false
	for _, line := range strings.Split(text, "\n") {
		if line == "----" {
			in = !in
			continue
		}
		if in {
			b.WriteString(line + "\n")
		}
	}
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(text, -1) {
		b.WriteString(m[1] + "\n")
	}
	return b.String()
}

// Every "sidera OBJECT [VERB]" the manual shows as code is a command sidera
// has, so that a command renamed or removed breaks this test until the
// manual follows.
func TestCommandsExist(t *testing.T) {
	p := flags.NewParser(&command.Commands{}, flags.Default)
	seen := 0
	for _, m := range regexp.MustCompile(`(?m)\bsidera ([a-z]+)(?: ([a-z]+))?`).FindAllStringSubmatch(code(manual(t)), -1) {
		c := p.Find(m[1])
		if c == nil {
			t.Errorf("the manual shows %q: sidera has no command %s", m[0], m[1])
			continue
		}
		seen++
		if m[2] != "" && len(c.Commands()) > 0 && c.Find(m[2]) == nil {
			t.Errorf("the manual shows %q: %s has no verb %s", m[0], m[1], m[2])
		}
	}
	if seen < 10 {
		t.Errorf("only %d commands found in the manual", seen)
	}
}
