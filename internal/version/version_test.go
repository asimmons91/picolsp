package version

import "testing"

func TestDefaults(t *testing.T) {
	if Version != "dev" {
		t.Fatalf("Version default = %q, want %q", Version, "dev")
	}
	if PICO8Version != "0.2.7" {
		t.Fatalf("PICO8Version = %q, want %q", PICO8Version, "0.2.7")
	}
}
