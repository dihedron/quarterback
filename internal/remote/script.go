// Package remote runs scriptlets on targets (spec §10): short POSIX sh
// programs sent on standard input behind a preamble and srlib, whose framed
// records the engine reads back. Target does it over any Runner; Pool is the
// SSH transport of a run, with its connections and host leases.
package remote

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

//go:embed sh/*.sh
var scripts embed.FS

// script returns an embedded scriptlet.
func script(name string) string {
	b, err := scripts.ReadFile("sh/" + name + ".sh")
	if err != nil {
		panic(err) // a constant name: caught by the first test
	}
	return string(b)
}

// LibHash is the SHA-256 of srlib, for the exec events.
var LibHash = func() string {
	sum := sha256.Sum256([]byte(script("srlib")))
	return hex.EncodeToString(sum[:])
}()

// path is the PATH of every scriptlet.
const path = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/usr/pkg/sbin:/usr/pkg/bin"

var envPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// quote makes s one word of sh.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// become says how to change user, if User is not empty.
type become struct {
	Method   string // sudo or doas
	User     string
	Password []byte // sudo only; nil: no password is needed
	path     string // tests prepend a directory for fake sudo/doas
}

// request is one scriptlet to run.
type request struct {
	text        string
	args        []string
	env         map[string]string
	interpreter string // "" or "sh", "bash"
	stdin       bool   // the scriptlet reads standard input
	become      become
	shell       string // the target's sh; tests try others
}

// assembled is a request ready to send: the command, the same for every
// scriptlet but for the user, and what comes first on its standard input.
type assembled struct {
	command string
	input   []byte
	nonce   string
}

// assemble builds the command and its input. Arguments and environment
// travel with the script, so that neither the login shell nor ps see them.
// The script is one compound command: a connection cut halfway leaves the
// shell with a syntax error, not with half of the work.
func assemble(r request) (*assembled, error) {
	shell := r.shell
	if shell == "" {
		shell = "/bin/sh"
	}
	switch r.interpreter {
	case "", "sh":
	case "bash":
		shell = "bash"
	default:
		return nil, fmt.Errorf("interpreter %q is not supported (sh, bash)", r.interpreter)
	}
	nonce := strings.ToLower(rand.Text())
	var b strings.Builder
	fmt.Fprintf(&b, "set -eu\numask 022\nLC_ALL=C PATH=%s\nexport LC_ALL PATH\nSR_NONCE=%s\n", path, nonce)
	b.WriteString(script("srlib"))
	for _, k := range slices.Sorted(maps.Keys(r.env)) {
		if !envPattern.MatchString(k) || k == "SR_NONCE" || k == "IFS" {
			return nil, fmt.Errorf("invalid environment variable name %q", k)
		}
		fmt.Fprintf(&b, "export %s=%s\n", k, quote(r.env[k]))
	}
	b.WriteString("set --")
	for _, a := range r.args {
		b.WriteString(" " + quote(a))
	}
	b.WriteString("\n{\nsr__rec begin - ''\n" + r.text + "\n} 3>&1")
	if !r.stdin {
		b.WriteString(" </dev/null")
	}
	b.WriteString("\n")
	text := b.String()
	if strings.ContainsRune(text, 0) {
		return nil, fmt.Errorf("a scriptlet, its arguments and its environment cannot hold a NUL byte")
	}

	a := &assembled{nonce: nonce}
	var input bytes.Buffer
	inner := shell + " -s"
	password := r.become.User != "" && r.become.Password != nil
	if password || r.stdin {
		// The shell may read ahead, and what follows the script is not for
		// it: read only len(text) bytes when stdin follows, else the rest.
		boot := `eval "$(cat)"`
		if r.stdin {
			boot = `eval "$(` + readScript(len(text)) + `)"`
		}
		if password {
			// sudo may not ask for the password, and then leaves it there;
			// use a separate marker so SR_NONCE never appears in argv
			marker := strings.ToLower(rand.Text())
			boot = `while IFS= read -r l; do [ "$l" = ` + marker + ` ] && break; done; unset l; ` + boot
			input.Write(r.become.Password)
			input.WriteString("\n" + marker + "\n")
		}
		inner = shell + " -c " + quote(boot)
	}
	input.WriteString(text)
	a.input = input.Bytes()

	var err error
	a.command, err = elevate(inner, r.become)
	return a, err
}

// readScript returns a POSIX sh command that copies exactly n bytes from stdin
// without reading past them. It prefers 4 KiB blocks with iflag=fullblock
// (GNU, BusyBox, uutils) and falls back to bs=1 where fullblock is absent.
func readScript(n int) string {
	const block = 4096
	var fast strings.Builder
	if q := n / block; q > 0 {
		fmt.Fprintf(&fast, "dd bs=%d count=%d iflag=fullblock 2>/dev/null", block, q)
	}
	if rem := n % block; rem > 0 {
		if fast.Len() > 0 {
			fast.WriteString("; ")
		}
		fmt.Fprintf(&fast, "dd bs=%d count=1 iflag=fullblock 2>/dev/null", rem)
	}
	return fmt.Sprintf("if dd count=0 iflag=fullblock </dev/null 2>/dev/null; then %s; else dd bs=1 count=%d 2>/dev/null; fi", fast.String(), n)
}

// elevate wraps a command to run as another user.
func elevate(inner string, b become) (string, error) {
	if b.User == "" {
		return "exec " + inner, nil
	}
	var c string
	switch {
	case b.Method == "doas" && b.Password != nil:
		return "", fmt.Errorf("doas cannot take a password: allow the command with nopass, or use sudo")
	case b.Method == "doas":
		c = "doas -n -u " + quote(b.User) + " " + inner
	case b.Password == nil:
		c = "sudo -n -u " + quote(b.User) + " -- " + inner
	case bytes.ContainsAny(b.Password, "\n\x00") || !utf8.Valid(b.Password):
		return "", fmt.Errorf("the password cannot be typed: it holds a line break or a NUL byte, or is not UTF-8")
	default:
		c = "sudo -k -S -p '' -u " + quote(b.User) + " -- " + inner
	}
	// the login shell may be any, and its PATH may lack sudo; never search
	// the login user's PATH before the safe system directories
	search := path
	if b.path != "" {
		search = b.path + ":" + path
	}
	return "exec /bin/sh -c " + quote("PATH="+search+"; export PATH; exec "+c), nil
}
