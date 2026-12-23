// Package module fetches, pins and checks the modules a project loads from Git
// (.specs/sidera-git-modules.md).
package module

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/dihedron/sidera/internal/plugin"
)

// Prefix starts the label of a module from Git.
const Prefix = "@git//"

var pathPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// Label is @git//REPO:PATH@REF.
type Label struct {
	Repo string // HOST/OWNER/REPO
	Path string // a .star file, from the root of the repository
	Ref  string // a tag, a branch or a commit
}

// ParseGit parses and checks a label of a module from Git.
func ParseGit(s string) (Label, error) {
	rest, ok := strings.CutPrefix(s, Prefix)
	if !ok {
		return Label{}, fmt.Errorf("load %q: not a Git module", s)
	}
	repo, rest, ok := strings.Cut(rest, ":")
	if !ok {
		return Label{}, fmt.Errorf("load %q: a Git module is @git//HOST/OWNER/REPO:PATH@REF", s)
	}
	i := strings.LastIndex(rest, "@")
	if i < 0 {
		return Label{}, fmt.Errorf("load %q: a Git module names its ref: @git//HOST/OWNER/REPO:PATH@REF", s)
	}
	l := Label{Repo: repo, Path: rest[:i], Ref: rest[i+1:]}
	if err := plugin.CheckRepo(l.Repo); err != nil {
		return Label{}, fmt.Errorf("load %q: %w", s, err)
	}
	if err := plugin.CheckRef(l.Ref); err != nil {
		return Label{}, fmt.Errorf("load %q: %w", s, err)
	}
	if err := CheckPath(l.Path); err != nil {
		return Label{}, fmt.Errorf("load %q: %w", s, err)
	}
	if !strings.HasSuffix(l.Path, ".star") {
		return Label{}, fmt.Errorf("load %q: modules end in .star", s)
	}
	return l, nil
}

// CheckPath refuses a path that leaves the repository's tree.
func CheckPath(p string) error {
	if !pathPattern.MatchString(p) || path.Clean(p) != p || strings.HasPrefix(p, "/") || p == ".." || strings.HasPrefix(p, "../") || p == "." {
		return fmt.Errorf("invalid path %q in a Git module", p)
	}
	return nil
}

// String is the label as written.
func (l Label) String() string { return Prefix + l.Repo + ":" + l.Path + "@" + l.Ref }

// Join is the label of a //PATH load made inside the module: the same
// repository at the same ref.
func (l Label) Join(p string) (Label, error) {
	if err := CheckPath(p); err != nil {
		return Label{}, err
	}
	return Label{Repo: l.Repo, Path: p, Ref: l.Ref}, nil
}
