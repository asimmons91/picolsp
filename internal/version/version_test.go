package version

import "testing"

func TestDefaults(t *testing.T) {
	if Version != "dev" {
		t.Fatalf("Version default = %q, want %q", Version, "dev")
	}
	if PICO8Version != "0.2.7" {
		t.Fatalf("PICO8Version = %q, want %q", PICO8Version, "0.2.7")
	}
	if SUPPORTED_PICO8 != PICO8Version {
		t.Fatalf("SUPPORTED_PICO8 = %q, want alias of PICO8Version %q", SUPPORTED_PICO8, PICO8Version)
	}
	if SUPPORTED_PICO8 != "0.2.7" {
		t.Fatalf("SUPPORTED_PICO8 = %q, want %q", SUPPORTED_PICO8, "0.2.7")
	}
}
