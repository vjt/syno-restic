package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"time"
)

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
	apiResponse(w, map[string]any{
		"version":     version,
		"uid":         os.Getuid(),
		"euid":        os.Geteuid(),
		"remote_user": env("REMOTE_USER"),
		"script_name": env("SCRIPT_NAME"),
	}, 0)
	return 0
}
