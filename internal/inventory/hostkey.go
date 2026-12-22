package inventory

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// MaxHostKeys bounds the keys of one host_key: a host has a few.
const MaxHostKeys = 16

// ParseHostKeys reads the host_key of a host (spec §5): one public key per
// line, in the format of authorized_keys and .pub files, without options.
// Empty lines and comments are skipped; certificates are refused, since the
// key itself is what is pinned.
func ParseHostKeys(text string) ([]ssh.PublicKey, error) {
	var keys []ssh.PublicKey
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
		switch {
		case err != nil:
			return nil, fmt.Errorf("host_key line %d: not a public key", i+1)
		case len(options) > 0:
			return nil, fmt.Errorf("host_key line %d: options or markers are not allowed", i+1)
		}
		if _, cert := key.(*ssh.Certificate); cert {
			return nil, fmt.Errorf("host_key line %d: a certificate, not a key", i+1)
		}
		if len(keys) == MaxHostKeys {
			return nil, fmt.Errorf("host_key: more than %d keys", MaxHostKeys)
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil, errors.New("host_key: no key")
	}
	return keys, nil
}
