package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// dsmUser asks DSM who the request's session belongs to: authenticate.cgi reads the CGI environment we
// inherited (cookies, X-SYNO-TOKEN) and prints the user name, or nothing and a non-zero exit.
func dsmUser() (string, int) {
	out, err := exec.Command("/usr/syno/synoman/webman/modules/authenticate.cgi").Output()
	rc := 0
	if e, ok := err.(*exec.ExitError); ok {
		rc = e.ExitCode()
	} else if err != nil {
		rc = -1
	}
	return strings.TrimSpace(string(out)), rc
}

// localAdmin reports whether user is listed in /etc/group's administrators line (local users only).
func localAdmin(user string) bool {
	b, err := os.ReadFile("/etc/group")
	if err != nil || user == "" {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, ":")
		if len(f) == 4 && f[0] == "administrators" {
			for _, m := range strings.Split(f[3], ",") {
				if m == user {
					return true
				}
			}
		}
	}
	return false
}

// apiResponse writes a CGI response with DSM's WebAPI envelope.
func apiResponse(w io.Writer, data any, errCode int) {
	fmt.Fprint(w, "Content-Type: application/json\r\n\r\n")
	body := map[string]any{"success": errCode == 0}
	if errCode == 0 {
		body["data"] = data
	} else {
		body["error"] = map[string]int{"code": errCode}
	}
	json.NewEncoder(w).Encode(body)
}

// api is the spike's probe endpoint: who DSM runs us as, and, with sleep=N, a response streamed for N seconds
// (one line a second) to find where DSM cuts a long CGI request. Thrown away after milestone 0.
func api(env func(string) string, w io.Writer) int {
	q, _ := url.ParseQuery(env("QUERY_STRING"))
	if n, err := strconv.Atoi(q.Get("sleep")); err == nil && n > 0 {
		fmt.Fprint(w, "Content-Type: text/plain\r\n\r\n")
		for i := 1; i <= n; i++ {
			fmt.Fprintf(w, "%d\n", i)
			if f, ok := w.(interface{ Sync() error }); ok {
				f.Sync()
			}
			time.Sleep(time.Second)
		}
		return 0
	}
	user, rc := dsmUser()
	apiResponse(w, map[string]any{
		"auth_user":   user,
		"auth_rc":     rc,
		"admin":       localAdmin(user),
		"version":     version,
		"uid":         os.Getuid(),
		"euid":        os.Geteuid(),
		"remote_user": env("REMOTE_USER"),
		"script_name": env("SCRIPT_NAME"),
	}, 0)
	return 0
}
