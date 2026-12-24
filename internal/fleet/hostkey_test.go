package fleet

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIE5i3JjDUaFwYb/wsfX2e/7oPtvcZMzxoQ+NyO4Y53UT root@vm"

func newKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestParseHostKeys(t *testing.T) {
	other := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(newKey(t))))
	keys, err := ParseHostKeys("# the keys of vm\n\n  " + testKey + "  \r\n" + other + "\n")
	if err != nil || len(keys) != 2 || ssh.FingerprintSHA256(keys[0]) != "SHA256:NBPRj7NmezAIT+gxC9RcI0hiulD68ObHti6GG7oX/pU" {
		t.Fatalf("%v %v", keys, err)
	}
	_, ca, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(ca)
	if err != nil {
		t.Fatal(err)
	}
	cert := &ssh.Certificate{Key: keys[0], CertType: ssh.HostCert, ValidPrincipals: []string{"vm"}, ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, signer); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"":                                          "no key",
		"# only a comment\n":                        "no key",
		"ssh-ed25519 AAAA":                          "line 1: not a public key",
		testKey + "\nnot a key":                     "line 2: not a public key",
		"@cert-authority * " + testKey:              "not a public key",
		`from="10.0.0.1" ` + testKey:                "options or markers",
		string(ssh.MarshalAuthorizedKey(cert)):      "a certificate",
		strings.Repeat(testKey+"\n", MaxHostKeys+1): "more than 16 keys",
	} {
		if _, err := ParseHostKeys(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40q: %v, want %q", text, err, want)
		}
	}
}

func TestHostKeysCarried(t *testing.T) {
	k := newKey(t)
	b := NewBuilder()
	if err := b.AddHost(Spec{Name: "a", HostKeys: []ssh.PublicKey{k}}); err != nil {
		t.Fatal(err)
	}
	inv, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if v := inv.Describe()[0]; len(inv.Host("a").HostKeys) != 1 || len(v.HostKeys) != 1 || v.HostKeys[0] != ssh.FingerprintSHA256(k) {
		t.Errorf("%+v", v)
	}
	h, err := inv.NewHost(Spec{Name: "b", HostKeys: []ssh.PublicKey{k}})
	if err != nil || len(h.HostKeys) != 1 {
		t.Errorf("%+v %v", h, err)
	}
}

// A host a fleet source cannot reach keeps its reason and no address: it
// is never dialled by its name.
func TestUnreachableCarried(t *testing.T) {
	b := NewBuilder()
	if err := b.AddHost(Spec{Name: "a", Unreachable: "no address yet"}); err != nil {
		t.Fatal(err)
	}
	inv, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if h, v := inv.Host("a"), inv.Describe()[0]; h.Address != "" || h.Unreachable != "no address yet" || v.Unreachable != "no address yet" {
		t.Errorf("%+v %+v", h, v)
	}
}

func FuzzParseHostKeys(f *testing.F) {
	f.Add(testKey)
	f.Add("# c\n" + testKey + "\n" + testKey)
	f.Add("@cert-authority * " + testKey)
	f.Fuzz(func(t *testing.T, text string) {
		keys, err := ParseHostKeys(text)
		if err == nil && (len(keys) == 0 || len(keys) > MaxHostKeys) {
			t.Fatalf("%d keys and no error", len(keys))
		}
	})
}
