package lang

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// GitPrefix starts the label of a module from Git
// (.specs/sidera-git-modules.md §2).
const GitPrefix = "@git//"

var (
	// repoPattern is HOST/OWNER/REPO of a module from Git: a lower-case host
	// with a dot and no port, and names that no shell or URL reads twice.
	repoPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)
	// refPattern is a tag, a branch or a commit.
	refPattern  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]{0,127}$`)
	pathPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	scpPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[A-Za-z0-9._/~-]+$`)
)

// CheckRef refuses a ref that Git would read as something else.
func CheckRef(ref string) error {
	if !refPattern.MatchString(ref) || strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".lock") || strings.HasSuffix(ref, ".") {
		return fmt.Errorf("invalid ref %q", ref)
	}
	return nil
}

// CheckRepo refuses what cannot name a repository.
func CheckRepo(repo string) error {
	if !repoPattern.MatchString(repo) || strings.Contains(repo, "..") || strings.HasSuffix(repo, ".git") {
		return fmt.Errorf("invalid repository %q (HOST/OWNER/REPO)", repo)
	}
	return nil
}

// GitLabel is @git//REPO:PATH@REF.
type GitLabel struct {
	Repo string // HOST/OWNER/REPO
	Path string // a .star file, from the root of the repository
	Ref  string // a tag, a branch or a commit
}

// ParseGit parses and checks a label of a module from Git.
func ParseGit(s string) (GitLabel, error) {
	rest, ok := strings.CutPrefix(s, GitPrefix)
	if !ok {
		return GitLabel{}, fmt.Errorf("load %q: not a Git module", s)
	}
	repo, rest, ok := strings.Cut(rest, ":")
	if !ok {
		return GitLabel{}, fmt.Errorf("load %q: a Git module is @git//HOST/OWNER/REPO:PATH@REF", s)
	}
	i := strings.LastIndex(rest, "@")
	if i < 0 {
		return GitLabel{}, fmt.Errorf("load %q: a Git module names its ref: @git//HOST/OWNER/REPO:PATH@REF", s)
	}
	l := GitLabel{Repo: repo, Path: rest[:i], Ref: rest[i+1:]}
	if err := CheckRepo(l.Repo); err != nil {
		return GitLabel{}, fmt.Errorf("load %q: %w", s, err)
	}
	if err := CheckRef(l.Ref); err != nil {
		return GitLabel{}, fmt.Errorf("load %q: %w", s, err)
	}
	if err := CheckGitPath(l.Path); err != nil {
		return GitLabel{}, fmt.Errorf("load %q: %w", s, err)
	}
	if !strings.HasSuffix(l.Path, ".star") {
		return GitLabel{}, fmt.Errorf("load %q: modules end in .star", s)
	}
	return l, nil
}

// CheckGitPath refuses a path that leaves the repository's tree.
func CheckGitPath(p string) error {
	if !pathPattern.MatchString(p) || path.Clean(p) != p || strings.HasPrefix(p, "/") || p == ".." || strings.HasPrefix(p, "../") || p == "." {
		return fmt.Errorf("invalid path %q in a Git module", p)
	}
	return nil
}

// String is the label as written.
func (l GitLabel) String() string { return GitPrefix + l.Repo + ":" + l.Path + "@" + l.Ref }

// Join is the label of a //PATH load made inside the module: the same
// repository at the same ref.
func (l GitLabel) Join(p string) (GitLabel, error) {
	if err := CheckGitPath(p); err != nil {
		return GitLabel{}, err
	}
	return GitLabel{Repo: l.Repo, Path: p, Ref: l.Ref}, nil
}

// CheckGitURL accepts the URL of a repository in the https or SSH form, with
// no password.
func CheckGitURL(u string) error {
	if scpPattern.MatchString(u) && !strings.HasPrefix(u, "-") {
		return nil
	}
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "https" && p.Scheme != "ssh") || p.Host == "" || p.Opaque != "" || p.RawQuery != "" || p.Fragment != "" {
		return fmt.Errorf("invalid repository URL: it is https://... or the SSH form")
	}
	if _, ok := p.User.Password(); ok {
		return fmt.Errorf("repository URL with a password: let Git's credential helper hold it")
	}
	return nil
}
