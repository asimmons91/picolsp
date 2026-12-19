package source

import "testing"

func TestSpanHelpers(t *testing.T) {
	src := []byte("abc\ndef\r\nghi\rjkl")
	s := Span{Start: 1, End: 3}
	if s.Len() != 2 || s.Empty() || !s.Contains(1) || !s.Contains(2) || s.Contains(3) {
		t.Fatalf("span helpers incorrect for %+v", s)
	}
	if got := string(s.Slice(src)); got != "bc" {
		t.Fatalf("Slice = %q", got)
	}
	if got := string((Span{Start: -4, End: 99}).Slice(src)); got != string(src) {
		t.Fatalf("clamped Slice = %q", got)
	}
	for _, sp := range []Span{{Start: 0, End: -1}, {Start: -5, End: -1}, {Start: 4, End: 2}} {
		if got := sp.Slice(src); len(got) != 0 {
			t.Fatalf("Slice(%+v) = %q, want empty", sp, got)
		}
	}
	idx := NewLineIndex(src)
	wantLines := []int{0, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3}
	for off, want := range wantLines {
		if got := idx.Line(off); got != want {
			t.Errorf("Line(%d) = %d, want %d", off, got, want)
		}
	}
	if got := idx.Line(len(src)); got != 3 {
		t.Errorf("Line(EOF) = %d, want 3", got)
	}
}
