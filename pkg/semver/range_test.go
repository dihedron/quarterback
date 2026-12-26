package semver

import (
	"strings"
	"testing"
)

func TestRange(t *testing.T) {
	for _, c := range []struct {
		in      string
		inside  []string // satisfy it
		outside []string
	}{
		{"[0.10.3,)", []string{"0.10.3", "0.11.0", "1.0.0"}, []string{"0.10.2", "0.9.9"}},
		{"[0.10.3,0.12.0)", []string{"0.10.3", "0.11.9"}, []string{"0.10.2", "0.12.0"}},
		{"(0.1.0,0.2.0]", []string{"0.1.1", "0.2.0"}, []string{"0.1.0", "0.2.1"}},
		{"[1.2.3,1.2.3]", []string{"1.2.3"}, []string{"1.2.2", "1.2.4"}},
		{"(,1.0.0)", []string{"0.0.0", "0.9.0"}, []string{"1.0.0"}},
		{"[1.0.0,1.0.0]", []string{"1.0.0"}, []string{"1.0.1"}},
	} {
		r, err := ParseRange(c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		for want, vs := range map[bool][]string{true: c.inside, false: c.outside} {
			for _, s := range vs {
				v, err := ParseVersion(s)
				if err != nil {
					t.Fatal(err)
				}
				if r.Contains(v) != want {
					t.Errorf("%q contains %s: want %v", c.in, s, want)
				}
			}
		}
	}
	r, err := ParseRange(" [ 1.2.3 , 2.0.0 ) ")
	if err != nil || r.String() != "[1.2.3,2.0.0)" || r.IsZero() || !(Range{}).IsZero() {
		t.Errorf("got %q, %v", r, err)
	}
	if b, err := r.MarshalText(); err != nil || string(b) != "[1.2.3,2.0.0)" {
		t.Errorf("text: %q, %v", b, err)
	}
}

func TestInvalidRange(t *testing.T) {
	for _, in := range []string{
		"", "  ", "1.2.3", "[1.2.3]", "[1.2.3", "1.2.3,2.0.0", "[1.2.3 2.0.0)", "[1.2,)", "[1.2.3,2.0.0,3.0.0)", "{1.2.3,2.0.0}",
		"[", "]", ",", "(", "[,", ",)", "(,)", "[,]", "[1.2.3,]", "[,1.2.3)", "[1.0.0,2.0.0)[3.0.0,)",
		"[2.0.0,1.0.0)", "[1.0.0,1.0.0)", "(1.0.0,1.0.0]", "(1.0.0,1.0.1)", "(,0.0.0)", ">=1.2.3", ">=1.2.3 <2.0.0", "^1.2.3",
		"[1.0.0," + strings.Repeat(" ", 256) + ")",
	} {
		if r, err := ParseRange(in); err == nil {
			t.Errorf("%q: got %v, want an error", in, r)
		}
	}
}

// FuzzParseRange checks that a range that parses can be satisfied, and prints
// back to an equal one.
func FuzzParseRange(f *testing.F) {
	for _, s := range []string{"[1.2.3,)", "[0.10.3,0.12.0)", "[1.0.0,1.0.0]", "(1.0.0,1.0.1)", "", "^1.0.0", "[999999999.999999999.999999999,)"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r, err := ParseRange(s)
		if err != nil {
			return
		}
		if !r.possible() {
			t.Errorf("%q parses, and no version satisfies it", s)
		}
		w, err := ParseRange(r.String())
		if err != nil || w.String() != r.String() {
			t.Errorf("%q parsed as %v, which reads back as %v, %v", s, r, w, err)
		}
	})
}
