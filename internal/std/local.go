package std

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/dihedron/sidereal/pkg/sdk"
)

type localReadIn struct {
	Src string `sidereal:"src,required" doc:"a file of the project"`
}

type localReadOut struct {
	Content string `sidereal:"content" doc:"as text; bytes that are not UTF-8 are replaced"`
}

type localWriteIn struct {
	Dest      string `sidereal:"dest,required" doc:"a file of the project, relative to its directory"`
	Content   string `sidereal:"content" doc:"text, up to 16 MiB; not a secret"`
	Mode      string `sidereal:"mode,default=0644" doc:"octal, such as \"0600\""`
	Overwrite bool   `sidereal:"overwrite" doc:"replace a file that is there and differs; without it, such a file fails the call"`
}

type localWriteOut struct {
	Path string `sidereal:"path" doc:"the file, relative to the project"`
}

// localOps read the controller's files: a course sees them only through an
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
		sdk.LocalOp[localWriteIn, localWriteOut]{
			Name: "write", Doc: "Write text to a file of the project on the controller; a different file there is replaced only with overwrite = True", Idempotent: true,
			Check: func(_ sdk.Ctx, in localWriteIn) (sdk.Plan[localWriteOut], error) {
				return e.planWrite(in)
			},
			Apply: func(_ sdk.Ctx, in localWriteIn, _ sdk.Plan[localWriteOut]) (localWriteOut, error) {
				return e.write(in)
			},
		},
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

// planWrite compares the file at in.Dest with what the course wants there.
func (e Env) planWrite(in localWriteIn) (sdk.Plan[localWriteOut], error) {
	name := filepath.Clean(filepath.FromSlash(in.Dest))
	p := sdk.Plan[localWriteOut]{Out: localWriteOut{Path: filepath.ToSlash(name)}}
	if !filepath.IsLocal(name) {
		return p, sdk.Errorf("local_file", "%s: not a path inside the project", in.Dest)
	}
	if !modePattern.MatchString(in.Mode) {
		return p, invalid("mode %q: want octal digits, such as \"0644\"", in.Mode)
	}
	m, _ := strconv.ParseUint(in.Mode, 8, 32) // the pattern allows octal digits only
	if m > 0o777 {
		return p, invalid("mode %q: only permission bits, up to 0777", in.Mode)
	}
	if len(in.Content) > maxLocal {
		return p, sdk.Errorf("local_file", "%s: content larger than %d bytes", in.Dest, maxLocal)
	}
	root, err := os.OpenRoot(e.Root)
	if err != nil {
		return p, sdk.Errorf("local_file", "%v", err)
	}
	defer func() { _ = root.Close() }()
	want := []byte(in.Content)
	fi, err := root.Stat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.Changed, p.Diff = true, diff(p.Out.Path, nil, want)
		return p, nil
	case err != nil:
		return p, sdk.Errorf("local_file", "%s: %v", in.Dest, err)
	case !fi.Mode().IsRegular():
		return p, sdk.Errorf("local_file", "%s: not a regular file", in.Dest)
	}
	var before []byte
	if fi.Size() <= maxLocal {
		if before, err = root.ReadFile(name); err != nil {
			return p, sdk.Errorf("local_file", "%s: %v", in.Dest, err)
		}
	}
	p.Diff = diff(p.Out.Path, before, want)
	// shortcut: Windows keeps no Unix permissions, so only the content counts there
	if perm := fi.Mode().Perm(); runtime.GOOS != "windows" && perm != fs.FileMode(m) {
		p.Diff += fmt.Sprintf("%s: mode %04o -> %04o\n", p.Out.Path, perm, m)
	}
	p.Changed = p.Diff != "" || !bytes.Equal(before, want)
	if p.Changed && !in.Overwrite {
		return p, sdk.Errorf("local_file", "%s is there and differs: overwrite = True replaces it", in.Dest)
	}
	return p, nil
}

// write puts the content in a temporary file next to in.Dest and renames
// it, so a reader never sees half of it.
func (e Env) write(in localWriteIn) (localWriteOut, error) {
	p, err := e.planWrite(in)
	if err != nil || !p.Changed {
		return p.Out, err
	}
	m, _ := strconv.ParseUint(in.Mode, 8, 32) // checked by planWrite
	perm := fs.FileMode(m)
	root, err := os.OpenRoot(e.Root)
	if err != nil {
		return p.Out, sdk.Errorf("local_file", "%v", err)
	}
	defer func() { _ = root.Close() }()
	name := filepath.FromSlash(p.Out.Path)
	if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return p.Out, sdk.Errorf("local_file", "%s: %v", in.Dest, err)
	}
	var r [8]byte
	_, _ = rand.Read(r[:]) // never fails
	tmp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+".sidereal-"+hex.EncodeToString(r[:]))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return p.Out, sdk.Errorf("local_file", "%s: %v", in.Dest, err)
	}
	_, err = f.WriteString(in.Content)
	err = errors.Join(err, f.Sync(), f.Close(), root.Chmod(tmp, perm)) // Chmod: past the umask
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
		return p.Out, sdk.Errorf("local_file", "%s: %v", in.Dest, err)
	}
	return p.Out, nil
}
