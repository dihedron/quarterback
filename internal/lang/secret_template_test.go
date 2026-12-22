package lang

import (
	"context"
	"errors"
	"slices"
	"testing"

	"go.starlark.net/starlark"

	"github.com/dihedron/sidereal/internal/secret"
)

// A secret template is rendered when it is revealed: each secret and the
// whole text go to the redactor; a secret that cannot be read stops it.
func TestSecretTemplateReveal(t *testing.T) {
	pw := &Secret{ref: secret.Ref{Backend: "env", Location: "PW"}}
	v, err := templateRender(nil, starlark.NewBuiltin("template.render", nil), starlark.Tuple{starlark.String("u={{.u}} p={{index .l 0}}")},
		[]starlark.Tuple{{starlark.String("u"), starlark.String("app")}, {starlark.String("l"), starlark.NewList([]starlark.Value{pw})}})
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(*Secret)
	if !ok || s.String() != "<secret>" {
		t.Fatalf("%v", v)
	}
	var hidden []string
	r := &runtime{protect: func(v string) { hidden = append(hidden, v) }}
	r.resolve = func(_ context.Context, ref secret.Ref) ([]byte, error) {
		if ref.Location == "PW" {
			return []byte("hush"), nil
		}
		return nil, errors.New("no such secret")
	}
	got, err := r.reveal(t.Context(), s)
	if err != nil || string(got) != "u=app p=hush" || !slices.Equal(hidden, []string{"hush", "u=app p=hush"}) {
		t.Fatalf("%q %v %q", got, err, hidden)
	}
	pw.ref.Location = "GONE"
	if _, err := r.reveal(t.Context(), s); err == nil {
		t.Error("a secret that cannot be read")
	}
}
