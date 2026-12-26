package semver

import (
	"errors"
	"fmt"
	"strings"
)

// Caps of a range, which may come from code nobody has checked.
const (
	maxRange       = 256
	maxComparisons = 8
)

// Range is one or more comparisons with a version, all of which must hold,
// such as ">=0.10.3 <0.12.0" (.specs/sidera-versions.md §2). The zero Range
// was not declared.
type Range struct{ cmps []comparison }

type comparison struct {
	op string // >=, >, <=, < or =
	v  Version
}

func (c comparison) holds(v Version) bool {
	n := v.Compare(c.v)
	switch c.op {
	case ">=":
		return n >= 0
	case ">":
		return n > 0
	case "<=":
		return n <= 0
	case "<":
		return n < 0
	default:
		return n == 0
	}
}

// ParseRange reads a range. One that no version can satisfy is an error.
func ParseRange(s string) (Range, error) {
	fail := func(format string, args ...any) (Range, error) {
		return Range{}, fmt.Errorf("invalid range %q: %w", s, fmt.Errorf(format, args...))
	}
	if len(s) > maxRange {
		return Range{}, fmt.Errorf("invalid range: longer than %d characters", maxRange)
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return Range{}, errors.New("empty range")
	}
	if len(fields) > maxComparisons {
		return fail("more than %d comparisons", maxComparisons)
	}
	var r Range
	for _, f := range fields {
		ver := strings.TrimLeft(f, "<>=")
		op := f[:len(f)-len(ver)]
		switch op {
		case ">=", ">", "<=", "<", "=":
		default:
			return fail("%q: want >=, >, <=, < or = and a version, such as >=1.2.3", f)
		}
		v, err := ParseVersion(ver)
		if err != nil {
			return fail("%w", err)
		}
		r.cmps = append(r.cmps, comparison{op, v})
	}
	if !r.possible() {
		return fail("no version satisfies it")
	}
	return r, nil
}

// possible tells whether some version satisfies r: if one does, so does the
// lowest that its lower bounds allow.
func (r Range) possible() bool {
	var low Version
	for _, c := range r.cmps {
		v := c.v
		switch c.op {
		case ">":
			v.Patch++
		case ">=", "=":
		default:
			continue
		}
		if v.Compare(low) > 0 {
			low = v
		}
	}
	return r.Contains(low)
}

// Contains tells whether v satisfies every comparison.
func (r Range) Contains(v Version) bool {
	for _, c := range r.cmps {
		if !c.holds(v) {
			return false
		}
	}
	return true
}

// IsZero tells whether r is the zero Range: nothing was declared.
func (r Range) IsZero() bool { return len(r.cmps) == 0 }

func (r Range) String() string {
	out := make([]string, len(r.cmps))
	for i, c := range r.cmps {
		out[i] = c.op + c.v.String()
	}
	return strings.Join(out, " ")
}

// MarshalText writes r as it is declared.
func (r Range) MarshalText() ([]byte, error) { return []byte(r.String()), nil }
