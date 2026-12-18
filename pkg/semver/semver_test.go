package semver

import "testing"

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{"3.4.7": "3.4.7", "v3.4.7": "3.4.7", "0.0.0": "0.0.0", "999999999.0.1": "999999999.0.1"} {
		v, err := ParseVersion(in)
		if err != nil || v.String() != want {
			t.Errorf("%q: got %v, %v", in, v, err)
		}
	}
	for _, in := range []string{"", "3.4", "3", "3.4.7-rc1", "3.4.7+b1", "3.4.x", "v", "3..7", "1.2.3.4", "1000000000.0.0", "-1.0.0", " 3.4.7", "3.4.7\x1b[31m", "<script>"} {
		if v, err := ParseVersion(in); err == nil {
			t.Errorf("%q: got %v, want an error", in, v)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b Version
		want int
	}{
		{Version{1, 2, 3}, Version{1, 2, 3}, 0},
		{Version{1, 2, 3}, Version{1, 2, 4}, -1},
		{Version{1, 3, 0}, Version{1, 2, 9}, 1},
		{Version{2, 0, 0}, Version{1, 9, 9}, 1},
		{Version{0, 9, 9}, Version{1, 0, 0}, -1},
	} {
		if got := c.a.Compare(c.b); got != c.want {
			t.Errorf("%v vs %v: got %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// FuzzParseVersion checks that what parses prints back to an equal version.
func FuzzParseVersion(f *testing.F) {
	for _, s := range []string{"1.2.3", "v0.0.0", "999999999.1.2", "", "1.2", "1.2.3.4", "v1.x.3"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := ParseVersion(s)
		if err != nil {
			return
		}
		w, err := ParseVersion(v.String())
		if err != nil || w != v {
			t.Errorf("%q parsed as %v, which reads back as %v, %v", s, v, w, err)
		}
	})
}
