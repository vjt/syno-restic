package remote

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"
)

func TestNewSFTPKey(t *testing.T) {
	keyPEM, authorized, err := NewSFTPKey()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(keyPEM, "\n") || !strings.HasSuffix(keyPEM, `\n`) {
		t.Errorf("key not on one line with \\n escapes: %q", keyPEM)
	}
	blk, _ := pem.Decode([]byte(strings.ReplaceAll(keyPEM, `\n`, "\n")))
	if blk == nil || blk.Type != "PRIVATE KEY" {
		t.Fatalf("pem block = %+v", blk)
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := k.(ed25519.PrivateKey); !ok {
		t.Fatalf("key is %T, want ed25519.PrivateKey", k)
	}
	again, err := AuthorizedKey(keyPEM)
	if err != nil || again != authorized {
		t.Errorf("AuthorizedKey = %q, %v; want %q", again, err, authorized)
	}
	f := strings.Fields(authorized)
	if len(f) != 3 || f[0] != "ssh-ed25519" || f[2] != "syno-restic" {
		t.Fatalf("line = %q", authorized)
	}
	wire, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) != 51 || string(wire[:15]) != "\x00\x00\x00\x0bssh-ed25519" {
		t.Errorf("wire form: %d bytes, head %q", len(wire), wire[:min(15, len(wire))])
	}
	pub := k.(ed25519.PrivateKey).Public().(ed25519.PublicKey)
	if string(wire[19:]) != string(pub) {
		t.Error("wire key does not match the private key")
	}
	other, _, _ := NewSFTPKey()
	if other == keyPEM {
		t.Error("two keys are equal")
	}
}

func TestAuthorizedKeyRejects(t *testing.T) {
	for _, in := range []string{"", "nope", `-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n`} {
		if _, err := AuthorizedKey(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestNewSFTPKeyValidatesInRemote(t *testing.T) {
	keyPEM, _, _ := NewSFTPKey()
	r := &Remote{Name: "o", Type: "sftp", Options: map[string]string{
		"host": "h", "user": "u", "shell_type": "none", "key_pem": keyPEM}}
	if err := r.Validate(); err != nil {
		t.Errorf("generated key rejected: %v", err)
	}
}
