package lang

import (
	"strings"
	"testing"

	"go.starlark.net/syntax"
)

// Aliases for value tests.
const (
	syntaxNEQ   = syntax.NEQ
	syntaxSTAR  = syntax.STAR
	syntaxPIPE  = syntax.PIPE
	syntaxMINUS = syntax.MINUS
)

// FuzzParseType: type strings come from plugin manifests (untrusted). The
// parser never panics, and what it accepts prints back to a string it
// accepts again, unchanged.
func FuzzParseType(f *testing.F) {
	for _, s := range []string{"int", "list[map[string,enum{a,b}]]", "optional[secret]", "map[string,", "enum{a,a}", "list[list[list[int]]]"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		ty, err := ParseType(s)
		if err != nil {
			return
		}
		again, err := ParseType(ty.String())
		if err != nil || again.String() != ty.String() {
			t.Fatalf("%q -> %q -> %v, %v", s, ty, again, err)
		}
	})
}

// FuzzDecodeYAML: yaml.decode reads documents a course is given (untrusted).
// It never panics, and what it accepts converts to Starlark.
func FuzzDecodeYAML(f *testing.F) {
	for _, s := range []string{"a: 1\n", "- [x, {y: 2.5}]\n", "a: &x 1\nb: *x\n", "!!binary aGk=", "? [a]\n: b\n", "--- 1\n--- 2\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		v, err := DecodeYAML(src)
		if err != nil {
			return
		}
		if _, err := ToStarlark(v); err != nil {
			t.Fatalf("decoded %v but cannot convert it: %v", v, err)
		}
	})
}

// FuzzMarkers feeds scriptlet-like text to the marker parser: it never
// panics, text without markers passes unchanged, and a real marker inside
// any text resolves to its origin.
func FuzzMarkers(f *testing.F) {
	for _, s := range []string{"", "plain", "⟨unknown:", "⟨unknown:abc:1⟩", "⟨unknown:x⟩⟨unknown:", "a⟩b⟨unknown::⟩"} {
		f.Add(s, "tail")
	}
	r := newRuntime(nil, nil, 0, nil)
	r.setMode("check", "fuzz")
	u := r.unknown("t.op().out.addr")
	f.Fuzz(func(t *testing.T, pre, post string) {
		_ = markers(pre + post)
		if !strings.Contains(pre, markerOpen) && r.describeText(pre) != pre {
			t.Fatalf("%q changed", pre)
		}
		if strings.Contains(pre, markerOpen) || strings.Contains(post, markerOpen) {
			return
		}
		got := r.describeText(pre + u.String() + post)
		if !strings.Contains(got, "⟨unknown: t.op().out.addr⟩") || strings.Contains(got, r.token) && !strings.Contains(pre+post, r.token) {
			t.Fatalf("%q -> %q", pre+u.String()+post, got)
		}
	})
}
