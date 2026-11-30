package main

import (
	"bytes"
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
