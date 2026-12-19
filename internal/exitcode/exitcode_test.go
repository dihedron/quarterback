package exitcode

import (
	"errors"
	"fmt"
	"testing"
)

func TestOf(t *testing.T) {
	cause := errors.New("boom")
	for _, c := range []struct {
		err  error
		code int
		msg  string
	}{
		{nil, OK, ""},
		{cause, Failed, "boom"},
		{With(Usage, cause), Usage, "boom"},
		{fmt.Errorf("context: %w", With(Aborted, cause)), Aborted, "context: boom"},
		{With(Failed, nil), Failed, ""},
	} {
		if got := Of(c.err); got != c.code {
			t.Errorf("%v: code %d, want %d", c.err, got, c.code)
		}
		if c.err != nil {
			if got := Message(c.err); got != c.msg {
				t.Errorf("%v: message %q, want %q", c.err, got, c.msg)
			}
		}
	}
	if !errors.Is(With(Usage, cause), cause) {
		t.Error("the cause is not reachable")
	}
	if With(Changed, nil).Error() != "exit status 2" {
		t.Error(With(Changed, nil).Error())
	}
}
