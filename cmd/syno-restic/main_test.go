package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	version = "1.2.3"
	var out, errb bytes.Buffer
	if rc := run([]string{"version"}, &out, &errb); rc != 0 || out.String() != "1.2.3\n" {
		t.Fatalf("version: rc=%d out=%q", rc, out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"nope"}, &out, &errb); rc != 2 || errb.Len() == 0 {
		t.Fatalf("nope: rc=%d stderr=%q", rc, errb.String())
	}
}

func TestAPIShape(t *testing.T) {
	version = "9"
	var out bytes.Buffer
	env := map[string]string{"REMOTE_USER": "alice"}
	if rc := api(func(k string) string { return env[k] }, &out); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	head, body, ok := strings.Cut(out.String(), "\r\n\r\n")
	if !ok || head != "Content-Type: application/json" {
		t.Fatalf("head=%q", head)
	}
	var r struct {
		Success bool
		Data    struct {
			Version    string `json:"version"`
			RemoteUser string `json:"remote_user"`
		}
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil || !r.Success || r.Data.Version != "9" || r.Data.RemoteUser != "alice" {
		t.Fatalf("body=%q err=%v", body, err)
	}
}
