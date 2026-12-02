package remote

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var hostRE = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,253}$`)

func checkSFTP(r *Remote) error {
	o := r.Options
	if !hostRE.MatchString(o["host"]) {
		return fmt.Errorf("option %q: want 1-253 of A-Z a-z 0-9 . : -", "host")
	}
	if u := o["user"]; len(u) < 1 || len(u) > 64 || strings.ContainsAny(u, " :@/") {
		return fmt.Errorf("option %q: want 1-64 characters, none of space : @ /", "user")
	}
	if o["shell_type"] != "none" {
		return fmt.Errorf("option %q: want none", "shell_type")
	}
	if p, ok := o["port"]; ok {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
			return fmt.Errorf("option %q: want 1-65535", "port")
		}
	}
	if o["pass"] == "" && o["key_pem"] == "" {
		return errors.New(`one of options "pass" and "key_pem" is required`)
	}
	return nil
}

// NewSFTPKey makes an Ed25519 key. keyPEM is the PKCS#8 PEM on one line, each
// newline written as the two characters \n (what rclone's key_pem takes);
// authorizedKey is the line for the server's authorized_keys.
func NewSFTPKey() (keyPEM, authorizedKey string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", "", err
	}
	p := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	return strings.ReplaceAll(string(p), "\n", `\n`), authorizedLine(pub), nil
}

// AuthorizedKey derives the authorized_keys line from a keyPEM.
func AuthorizedKey(keyPEM string) (string, error) {
	blk, _ := pem.Decode([]byte(strings.ReplaceAll(keyPEM, `\n`, "\n")))
	if blk == nil {
		return "", errors.New("key_pem: no PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return "", fmt.Errorf("key_pem: %w", err)
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok {
		return "", errors.New("key_pem: not an Ed25519 key")
	}
	return authorizedLine(priv.Public().(ed25519.PublicKey)), nil
}

// authorizedLine is `ssh-ed25519 <base64 of the wire form> syno-restic`: the
// wire form is the length-prefixed algorithm name, then the length-prefixed key.
func authorizedLine(pub ed25519.PublicKey) string {
	const alg = "ssh-ed25519"
	w := binary.BigEndian.AppendUint32(nil, uint32(len(alg)))
	w = append(w, alg...)
	w = binary.BigEndian.AppendUint32(w, uint32(len(pub)))
	w = append(w, pub...)
	return alg + " " + base64.StdEncoding.EncodeToString(w) + " syno-restic"
}
