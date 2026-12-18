package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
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

func TestRunHelp(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		var stdout, stderr bytes.Buffer
		if code := run([]string{arg}, &stdout, &stderr); code != 0 {
			t.Fatalf("run(%q) exit code = %d, want 0; stderr=%q", arg, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "usage: picolsp") {
			t.Fatalf("run(%q) stdout = %q, want usage text", arg, stdout.String())
		}
		if !strings.Contains(stdout.String(), "tokens") || !strings.Contains(stdout.String(), "check") {
			t.Fatalf("run(%q) stdout = %q, want planned command names", arg, stdout.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("run(%q) stderr = %q, want empty", arg, stderr.String())
		}
	}
}

func TestVersionLDFlags(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "picolsp")
	cmd := exec.Command(
		"go", "build",
		"-ldflags", "-X github.com/asimmons91/picolsp/internal/version.Version=1.2.3-test",
		"-o", bin,
		".",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build with ldflags failed: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "version").CombinedOutput()
	if err != nil {
		t.Fatalf("%s version failed: %v\n%s", bin, err, out)
	}
	want := "picolsp 1.2.3-test (PICO-8 0.2.7)\n"
	if got := string(out); got != want {
		t.Fatalf("injected version output = %q, want %q", got, want)
	}
}
