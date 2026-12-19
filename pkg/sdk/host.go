package sdk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	pluginv1 "github.com/dihedron/quarterback/pkg/plugin/v1"
)

// chunk is the size of the pieces files travel in.
const chunk = 64 << 10

// Host is the target of one call. Its methods run on the host through the
// engine, as the user the call asks for (_become); they fail once the call
// is over.
type Host struct {
	Name   string
	handle string
	exec   pluginv1.ExecutorClient
}

// Script is a scriptlet: POSIX sh unless Interpreter says otherwise.
type Script struct {
	Name        string // for events
	Text        string
	Args        []string
	Interpreter string
	Stdin       []byte
	Env         map[string]string // never secrets: they go on Stdin
}

// Output is what a scriptlet left behind.
type Output struct {
	ExitCode       int
	Stdout, Stderr []byte
	Truncated      bool // Stdout or Stderr was cut at the engine's cap
	Records        []Record
}

// Record is a result record of a scriptlet (spec §10).
type Record struct {
	Type, Key string
	Value     []byte
}

// Exec runs a scriptlet. An exit code other than 0 is not an error.
func (h Host) Exec(ctx context.Context, s Script) (*Output, error) {
	r, err := h.exec.Exec(ctx, &pluginv1.ExecRequest{
		Handle: h.handle, Name: s.Name, Script: s.Text, Args: s.Args,
		Interpreter: s.Interpreter, Stdin: s.Stdin, Env: s.Env,
	})
	if err != nil {
		return nil, FromStatus(err)
	}
	out := &Output{ExitCode: int(r.GetExitCode()), Stdout: r.GetStdout(), Stderr: r.GetStderr(), Truncated: r.GetTruncated()}
	for _, rec := range r.GetRecords() {
		out.Records = append(out.Records, Record{Type: rec.GetType(), Key: rec.GetKey(), Value: rec.GetValue()})
	}
	return out, nil
}

// Put writes a file atomically, with the permission bits mode; owner is
// user[:group], empty to leave it.
func (h Host) Put(ctx context.Context, path string, mode uint32, owner string, r io.Reader) error {
	ctx, cancel := context.WithCancel(ctx) // an early return must not leave a half-sent file waiting
	defer cancel()
	st, err := h.exec.Put(ctx)
	if err != nil {
		return FromStatus(err)
	}
	err = st.Send(&pluginv1.PutRequest{Part: &pluginv1.PutRequest_Header{Header: &pluginv1.PutHeader{Handle: h.handle, Path: path, Mode: mode, Owner: owner}}})
	buf := make([]byte, chunk)
	for err == nil {
		n, rerr := r.Read(buf)
		if n > 0 {
			err = st.Send(&pluginv1.PutRequest{Part: &pluginv1.PutRequest_Chunk{Chunk: buf[:n]}})
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return fmt.Errorf("put %s: %w", path, rerr)
		}
	}
	// on a send error, the reason is in the answer
	_, err = st.CloseAndRecv()
	return FromStatus(err)
}

// Get reads a file of at most limit bytes.
func (h Host) Get(ctx context.Context, path string, limit int) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx) // stops the transfer on early return
	defer cancel()
	st, err := h.exec.Get(ctx, &pluginv1.GetRequest{Handle: h.handle, Path: path})
	if err != nil {
		return nil, FromStatus(err)
	}
	var b bytes.Buffer
	for {
		m, err := st.Recv()
		if errors.Is(err, io.EOF) {
			return b.Bytes(), nil
		}
		if err != nil {
			return nil, FromStatus(err)
		}
		if b.Len()+len(m.GetChunk()) > limit {
			return nil, fmt.Errorf("get %s: larger than %d bytes", path, limit)
		}
		b.Write(m.GetChunk())
	}
}

// Features returns the path of each of the tools names that the host has.
func (h Host) Features(ctx context.Context, names ...string) (map[string]string, error) {
	r, err := h.exec.Features(ctx, &pluginv1.FeaturesRequest{Handle: h.handle, Names: names})
	if err != nil {
		return nil, FromStatus(err)
	}
	return r.GetFeatures(), nil
}
