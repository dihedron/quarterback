package std

import (
	"strings"

	"github.com/dihedron/sidereal/pkg/sdk"
)

type localReadIn struct {
	Src string `sidereal:"src,required" doc:"a file of the project"`
}

type localReadOut struct {
	Content string `sidereal:"content" doc:"as text; bytes that are not UTF-8 are replaced"`
}

// localOps read the controller's files: a play sees them only through an
// operation, whose result replay returns (spec §3 and §6).
func localOps(e Env) []sdk.Operation {
	read := func(_ sdk.Ctx, in localReadIn) (localReadOut, error) {
		b, err := readLocal(e.local(in.Src))
		if err != nil {
			return localReadOut{}, err
		}
		return localReadOut{Content: strings.ToValidUTF8(string(b), "\uFFFD")}, nil
	}
	return []sdk.Operation{
		sdk.LocalOp[localReadIn, localReadOut]{
			Name: "read", Doc: "Read a file of the project on the controller; it changes nothing", Idempotent: true,
			Check: func(ctx sdk.Ctx, in localReadIn) (sdk.Plan[localReadOut], error) {
				out, err := read(ctx, in)
				return sdk.Plan[localReadOut]{Out: out}, err
			},
			// never called: Check finds no change
			Apply: func(ctx sdk.Ctx, in localReadIn, _ sdk.Plan[localReadOut]) (localReadOut, error) {
				return read(ctx, in)
			},
		},
	}
}
