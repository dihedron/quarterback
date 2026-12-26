package semver

import (
	"errors"
	"fmt"
	"strings"
)

// maxRange caps a range, which may come from code nobody has checked.
const maxRange = 256

// Range is an interval of versions, such as "[0.10.3,0.12.0)" or "[0.10.3,)"
// (.specs/sidera-versions.md §2). The zero Range was not declared.
type Range struct{ low, high *bound }

type bound struct {
	v         Version
	inclusive bool
}

// ParseRange reads a range. One that no version can satisfy is an error.
func ParseRange(s string) (Range, error) {
	fail := func(format string, args ...any) (Range, error) {
		return Range{}, fmt.Errorf("invalid range %q: %w", s, fmt.Errorf(format, args...))
	}
	if len(s) > maxRange {
		return Range{}, fmt.Errorf("invalid range: longer than %d characters", maxRange)
	}
	t := strings.TrimSpace(s)
	if t == "" {
		return Range{}, errors.New("empty range")
	}
	low, high, ok := strings.Cut(t[1:], ",")
	if !ok || !strings.ContainsAny(t[:1], "[(") || !strings.ContainsAny(t[len(t)-1:], "])") {
		return fail("want two versions between brackets, such as [1.2.3,2.0.0), or one, such as [1.2.3,)")
	}
	var r Range
	var err error
	if r.low, err = parseBound(low, t[0] == '['); err != nil {
		return fail("%w", err)
	}
	if r.high, err = parseBound(high[:len(high)-1], t[len(t)-1] == ']'); err != nil {
		return fail("%w", err)
	}
	if r.IsZero() {
		return fail("no version in it")
	}
	if !r.possible() {
		return fail("no version satisfies it")
	}
	return r, nil
}

// parseBound reads one end of a range; an open one is nil.
func parseBound(s string, inclusive bool) (*bound, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		if inclusive {
			return nil, errors.New("an end without a version takes a round bracket")
		}
		return nil, nil
	}
	v, err := ParseVersion(s)
	if err != nil {
		return nil, err
	}
	return &bound{v, inclusive}, nil
}

// possible tells whether some version satisfies r: if one does, so does the
// lowest that its lower end allows.
func (r Range) possible() bool {
	var low Version
	if r.low != nil {
		low = r.low.v
		if !r.low.inclusive {
			low.Patch++
		}
	}
	return r.Contains(low)
}

// Contains tells whether v is in r.
func (r Range) Contains(v Version) bool {
	if r.low != nil {
		if n := v.Compare(r.low.v); n < 0 || n == 0 && !r.low.inclusive {
			return false
		}
	}
	if r.high != nil {
		if n := v.Compare(r.high.v); n > 0 || n == 0 && !r.high.inclusive {
			return false
		}
	}
	return true
}

// IsZero tells whether r is the zero Range: nothing was declared.
func (r Range) IsZero() bool { return r.low == nil && r.high == nil }

// String writes r without spaces; the zero Range is "".
func (r Range) String() string {
	if r.IsZero() {
		return ""
	}
	open, low, high, end := "(", "", "", ")"
	if r.low != nil {
		low = r.low.v.String()
		if r.low.inclusive {
			open = "["
		}
	}
	if r.high != nil {
		high = r.high.v.String()
		if r.high.inclusive {
			end = "]"
		}
	}
	return open + low + "," + high + end
}

// MarshalText writes r as it is declared.
func (r Range) MarshalText() ([]byte, error) { return []byte(r.String()), nil }
