package dsmauth

import (
	"errors"
	"testing"
)

func TestAdmin(t *testing.T) {
	const adm = "root:x:0:\nadministrators:x:101:admin,alice\nusers:x:100:\n"
	for _, tc := range []struct {
		name    string
		user    string
		rc      int
		group   string
		groupEr error
		want    string
	}{
		{"member", "alice\n", 0, adm, nil, "alice"},
		{"first member", "admin", 0, adm, nil, "admin"},
		{"prefix of a member", "ali", 0, adm, nil, ""},
		{"not listed", "bob", 0, adm, nil, ""},
		{"rc 5", "alice", 5, adm, nil, ""},
		{"rc 7", "alice", 7, adm, nil, ""},
		{"rc -1", "alice", -1, adm, nil, ""},
		{"empty user", "", 0, adm, nil, ""},
		{"blank user", " \n", 0, adm, nil, ""},
		{"no administrators line", "alice", 0, "root:x:0:\nusers:x:100:alice\n", nil, ""},
		{"group error", "alice", 0, "", errors.New("boom"), ""},
		{"user with a list in it", "admin,alice", 0, adm, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &Gate{
				Authenticate: func() (string, int) { return tc.user, tc.rc },
				Group:        func() ([]byte, error) { return []byte(tc.group), tc.groupEr },
			}
			got, err := g.Admin()
			if tc.want == "" {
				if !errors.Is(err, ErrDenied) || got != "" {
					t.Fatalf("got %q, %v; want ErrDenied", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
