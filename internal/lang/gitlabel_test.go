package lang

import (
	"strings"
	"testing"
)

func TestParseGit(t *testing.T) {
	c := strings.Repeat("0", 40)
	for s, want := range map[string]string{
		"@git//github.com/dihedron/sidera-module-library:patroni/cluster.star@v0.1.0": "",
		"@git//github.com/o/r:a.star@main":                                            "",
		"@git//github.com/o/r:a/b.star@release/1.x":                                   "",
		"@git//github.com/o/r:a.star@" + c:                                            "",
		"//a.star":                                                                    "not a Git module",
		"@git//github.com/o/r@v1":                                                     "HOST/OWNER/REPO:PATH@REF",
		"@git//github.com/o/r:a.star":                                                 "names its ref",
		"@git//GitHub.com/o/r:a.star@v1":                                              "invalid repository",
		"@git//user@github.com/o/r:a.star@v1":                                         "invalid repository",
		"@git//github.com:443/o/r:a.star@v1":                                          "invalid repository",
		"@git//github.com/o/r/x:a.star@v1":                                            "invalid repository",
		"@git//github.com/o/..:a.star@v1":                                             "invalid repository",
		"@git//github.com/o/$(id):a.star@v1":                                          "invalid repository",
		"@git//github.com/o/r:../a.star@v1":                                           "invalid path",
		"@git//github.com/o/r:/a.star@v1":                                             "invalid path",
		"@git//github.com/o/r:a/./b.star@v1":                                          "invalid path",
		"@git//github.com/o/r:a b.star@v1":                                            "invalid path",
		"@git//github.com/o/r:a.py@v1":                                                "end in .star",
		"@git//github.com/o/r:a.star@-v1":                                             "invalid ref",
		"@git//github.com/o/r:a.star@v..1":                                            "invalid ref",
		"@git//github.com/o/r:a.star@":                                                "invalid ref",
		"@git//github.com/o/r:a.star@refs/heads/x.lock":                               "invalid ref",
		"@git//github.com/o/r:a.star@" + strings.Repeat("v", 129):                     "invalid ref",
	} {
		l, err := ParseGit(s)
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", s, err, want)
			continue
		}
		if err == nil && l.String() != s {
			t.Errorf("%s printed back as %s", s, l)
		}
	}
}

func TestJoin(t *testing.T) {
	l, err := ParseGit("@git//github.com/o/r:a/b.star@v1")
	if err != nil {
		t.Fatal(err)
	}
	j, err := l.Join("lib/c.star")
	if err != nil || j.String() != "@git//github.com/o/r:lib/c.star@v1" {
		t.Fatalf("Join = %s, %v", j, err)
	}
	if _, err := l.Join("../c.star"); err == nil {
		t.Error("joined a path out of the tree")
	}
}

func FuzzGitLabel(f *testing.F) {
	f.Add("@git//github.com/o/r:a/b.star@v1")
	f.Add("@git//github.com/o/r:a.star@" + strings.Repeat("a", 40))
	f.Fuzz(func(t *testing.T, s string) {
		l, err := ParseGit(s)
		if err != nil {
			return
		}
		if l.String() != s {
			t.Fatalf("%q printed back as %q", s, l)
		}
		if strings.Contains(l.Path, "..") && (strings.HasPrefix(l.Path, "../") || strings.Contains(l.Path, "/../")) {
			t.Fatalf("%q leaves the tree", s)
		}
		if strings.ContainsAny(l.Repo+l.Ref, " ;|&$`'\"\\\n:") || strings.HasPrefix(l.Ref, "-") {
			t.Fatalf("%q carries characters a shell or URL would read", s)
		}
	})
}

func TestCheckGitURL(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://github.com/o/r.git":      true,
		"ssh://git@github.com/o/r.git":    true,
		"git@github.com:o/r.git":          true,
		"https://u:pw@github.com/o/r.git": false,
		"http://github.com/o/r.git":       false,
		"file:///tmp/r":                   false,
		"ext::sh -c id":                   false,
		"--upload-pack=id":                false,
		"https://github.com/o/r?x=1":      false,
	} {
		if err := CheckGitURL(u); (err == nil) != ok {
			t.Errorf("%s: %v", u, err)
		}
	}
}
