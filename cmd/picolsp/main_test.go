package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("run(%v) exit code = %d, want 0; stderr=%q", args, code, stderr.String())
		}
		want := "picolsp dev (PICO-8 0.2.7)\n"
		if got := stdout.String(); got != want {
			t.Fatalf("run(%v) stdout = %q, want %q", args, got, want)
		}
		if stderr.Len() != 0 {
			t.Fatalf("run(%v) stderr = %q, want empty", args, stderr.String())
		}
	}
}

func TestRunNoArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code == 0 {
		t.Fatal("run(nil) exit code = 0, want non-zero")
	}
	if stdout.Len() != 0 {
		t.Fatalf("run(nil) stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "not yet implemented") {
		t.Fatalf("run(nil) stderr = %q, want not-yet-implemented message", stderr.String())
	}
}

func TestRunReservedCommands(t *testing.T) {
	for _, cmd := range []string{"tokens", "check"} {
		var stdout, stderr bytes.Buffer
		if code := run([]string{cmd}, &stdout, &stderr); code == 0 {
			t.Fatalf("run(%q) exit code = 0, want non-zero", cmd)
		}
		if stdout.Len() != 0 {
			t.Fatalf("run(%q) stdout = %q, want empty", cmd, stdout.String())
		}
		if !strings.Contains(stderr.String(), "not yet implemented") {
			t.Fatalf("run(%q) stderr = %q, want not-yet-implemented message", cmd, stderr.String())
		}
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"bogus"}, &stdout, &stderr); code == 0 {
		t.Fatal("run(bogus) exit code = 0, want non-zero")
	}
	if stdout.Len() != 0 {
		t.Fatalf("run(bogus) stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "usage: picolsp") {
		t.Fatalf("run(bogus) stderr = %q, want usage text", stderr.String())
	}
}

func TestRunExtraVersionArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"version", "extra"}, &stdout, &stderr); code == 0 {
		t.Fatal("run(version, extra) exit code = 0, want non-zero")
	}
	if stdout.Len() != 0 {
		t.Fatalf("run(version, extra) stdout = %q, want empty", stdout.String())
	}
}
