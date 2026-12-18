// Package semver reads quarterback's versions: MAJOR.MINOR.PATCH, numbers only,
// with an optional leading "v". It is deliberately small: no pre-release or
// build suffix. The version command uses it to compare the running version
// with the latest release on GitHub.
package semver

import (
	"fmt"
	"strings"
)

// maxDigits keeps a part within a uint32.
const maxDigits = 9

// Version is MAJOR.MINOR.PATCH.
type Version struct{ Major, Minor, Patch uint32 }

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Compare gives -1, 0 or 1.
func (v Version) Compare(o Version) int {
	for _, p := range [][2]uint32{{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch}} {
		switch {
		case p[0] < p[1]:
			return -1
		case p[0] > p[1]:
			return 1
		}
	}
	return 0
}

// part reads one number of at most nine digits.
func part(s string) (uint32, error) {
	if s == "" || len(s) > maxDigits {
		return 0, fmt.Errorf("%q is not a number of 1 to %d digits", s, maxDigits)
	}
	var n uint32
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%q is not a number of 1 to %d digits", s, maxDigits)
		}
		n = n*10 + uint32(c-'0')
	}
	return n, nil
}

// ParseVersion reads MAJOR.MINOR.PATCH, with an optional leading "v".
func ParseVersion(s string) (Version, error) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("invalid version %q: MAJOR.MINOR.PATCH", s)
	}
	var n [3]uint32
	for i, p := range parts {
		v, err := part(p)
		if err != nil {
			return Version{}, fmt.Errorf("invalid version %q: %w", s, err)
		}
		n[i] = v
	}
	return Version{n[0], n[1], n[2]}, nil
}
