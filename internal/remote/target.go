package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/dihedron/sidereal/internal/lang"
	pluginv1 "github.com/dihedron/sidereal/pkg/plugin/v1"
)

// MaxOutput caps the standard output, records apart, and the standard error
// of a scriptlet that the engine keeps.
const MaxOutput = 1 << 20

// The error kinds of the transport.
const (
	KindUnreachable = "unreachable"
	KindBecome      = "become_failed"
	KindLeased      = "host_leased"
	KindMissingTool = "missing_tool"
	KindProtocol    = "protocol"
	KindNotYet      = "timeout" // what was waited for did not happen
)

func failf(kind, format string, args ...any) error {
	return &lang.OpError{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// Runner runs a command line for the login shell of a target, until it ends
// or ctx does. The error is for a command that could not run or whose end is
// not known; an exit code other than 0 is not one.
type Runner func(ctx context.Context, command string, stdin io.Reader, stdout, stderr io.Writer) (int, error)

// Target runs scriptlets through a Runner.
type Target struct {
	Run Runner
	// Method is how to become another user: "sudo" (the default) or "doas".
	Method string
	// Password is what sudo asks for; nil if it does not.
	Password []byte

	shell      string // see request
	becomePath string // tests prepend a directory for fake sudo/doas
}

// result is what a scriptlet did.
type result struct {
	code    int
	records []*pluginv1.Record
	stderr  *capped
}

// do runs a scriptlet with its raw output going to raw.
func (t *Target) do(ctx context.Context, user string, r request, stdin io.Reader, raw io.Writer) (*result, error) {
	method := t.Method
	if method == "" {
		method = "sudo"
	}
	r.become = become{Method: method, User: user, Password: t.Password, path: t.becomePath}
	r.stdin, r.shell = stdin != nil, t.shell
	a, err := assemble(r)
	if err != nil {
		return nil, err
	}
	var in io.Reader = bytes.NewReader(a.input)
	if stdin != nil {
		in = io.MultiReader(in, stdin)
	}
	p := newParser(a.nonce, raw)
	res := &result{stderr: &capped{max: MaxOutput}}
	if res.code, err = t.Run(ctx, a.command, in, p, res.stderr); err != nil {
		return nil, err
	}
	if err := p.close(); err != nil {
		kind := "error" // raw refused it
		if errors.Is(err, errProtocol) {
			kind = KindProtocol
		}
		return nil, failf(kind, "%v", err)
	}
	if !p.begun {
		said := lastLine(res.stderr.String())
		if user != "" {
			return nil, failf(KindBecome, "cannot become %s with %s (exit code %d)%s", user, method, res.code, said)
		}
		return nil, failf(KindProtocol, "the scriptlet did not start (exit code %d)%s", res.code, said)
	}
	res.records = p.records
	return res, nil
}

// lastLine is ": " and the last line of s, where a command says what is wrong.
func lastLine(s string) string {
	s = strings.TrimSpace(s)
	s = s[strings.LastIndexByte(s, '\n')+1:]
	if s == "" {
		return ""
	}
	return ": " + strings.ToValidUTF8(s[:min(len(s), 300)], "")
}

// out is the value of an out record; empty if there is none.
func (r *result) out(key string) string {
	for _, rec := range r.records {
		if rec.GetType() == "out" && rec.GetKey() == key {
			return string(rec.GetValue())
		}
	}
	return ""
}

// err is the failure of one of the engine's own scriptlets.
func (r *result) err() error {
	for _, rec := range r.records {
		if rec.GetType() == "fail" {
			return failf(rec.GetKey(), "%s", rec.GetValue())
		}
	}
	if r.code != 0 {
		return failf("error", "exit code %d%s", r.code, lastLine(r.stderr.String()))
	}
	return nil
}

// own runs one of the engine's scriptlets.
func (t *Target) own(ctx context.Context, user, name string, stdin io.Reader, raw io.Writer, args ...string) (*result, error) {
	res, err := t.do(ctx, user, request{text: script(name), args: args}, stdin, raw)
	if err != nil {
		return nil, err
	}
	return res, res.err()
}

// Exec runs a plugin's scriptlet.
func (t *Target) Exec(ctx context.Context, user string, r *pluginv1.ExecRequest) (*pluginv1.ExecResponse, error) {
	raw := &capped{max: MaxOutput}
	if r.GetInterpreter() == "raw" {
		return t.raw(ctx, user, r, raw)
	}
	var stdin io.Reader
	if len(r.GetStdin()) > 0 {
		stdin = bytes.NewReader(r.GetStdin())
	}
	res, err := t.do(ctx, user, request{text: r.GetScript(), args: r.GetArgs(), env: r.GetEnv(), interpreter: r.GetInterpreter()}, stdin, raw)
	if err != nil {
		return nil, err
	}
	return &pluginv1.ExecResponse{
		ExitCode: int32(res.code), //nolint:gosec // an exit code
		Stdout:   raw.Bytes(), Stderr: res.stderr.Bytes(), Truncated: raw.truncated || res.stderr.truncated,
		Records: res.records,
	}, nil
}

// raw runs a command line as it is, for a host without a working sh: without
// srlib, arguments or another user.
func (t *Target) raw(ctx context.Context, user string, r *pluginv1.ExecRequest, out *capped) (*pluginv1.ExecResponse, error) {
	if user != "" || len(r.GetArgs()) > 0 || len(r.GetEnv()) > 0 {
		return nil, failf("invalid_argument", "a raw command runs as the login user, without arguments or environment")
	}
	stderr := &capped{max: MaxOutput}
	code, err := t.Run(ctx, r.GetScript(), bytes.NewReader(r.GetStdin()), out, stderr)
	if err != nil {
		return nil, err
	}
	return &pluginv1.ExecResponse{
		ExitCode: int32(code), //nolint:gosec // an exit code
		Stdout:   out.Bytes(), Stderr: stderr.Bytes(), Truncated: out.truncated || stderr.truncated,
	}, nil
}

// Put writes a file atomically, unless it has the content already.
func (t *Target) Put(ctx context.Context, user string, h *pluginv1.PutHeader, data io.Reader) error {
	// the checksum comes before the content, which may not fit in memory
	f, err := os.CreateTemp("", "sidereal-put-*")
	if err != nil {
		return fmt.Errorf("put %s: %w", h.GetPath(), err)
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, sum), data); err != nil {
		return fmt.Errorf("put %s: %w", h.GetPath(), err)
	}
	args := []string{absolute(h.GetPath()), strconv.FormatUint(uint64(h.GetMode()), 8), h.GetOwner(), hex.EncodeToString(sum.Sum(nil))}
	res, err := t.own(ctx, user, "put_check", nil, io.Discard, args...)
	if err != nil || res.out("same") != "" {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("put %s: %w", h.GetPath(), err)
	}
	_, err = t.own(ctx, user, "put", f, io.Discard, args...)
	return err
}

// Get streams a file to w.
func (t *Target) Get(ctx context.Context, user, path string, w io.Writer) error {
	_, err := t.own(ctx, user, "get", nil, w, absolute(path))
	return err
}

// absolute keeps a relative path from being read as an option.
func absolute(p string) string {
	if strings.HasPrefix(p, "/") {
		return p
	}
	return "./" + p
}

var toolPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]{0,127}$`)

// Features returns the paths of the tools names that the target has.
func (t *Target) Features(ctx context.Context, names []string) (map[string]string, error) {
	for _, n := range names {
		if !toolPattern.MatchString(n) {
			return nil, fmt.Errorf("invalid feature name %q", n)
		}
	}
	res, err := t.own(ctx, "", "probe", nil, io.Discard, names...)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range res.records {
		out[r.GetKey()] = string(r.GetValue())
	}
	return out, nil
}
