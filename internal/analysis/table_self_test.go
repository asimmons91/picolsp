package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestTableFieldSelfCompletionAndHover(t *testing.T) {
	uri := source.FileURI("/cart/tableself.lua")
	code := `player = {
  x = 64,
  y = 64,
  draw = function(self)
    local a = self.x
    self.
  end,
}
`
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "    self.") + len("    self.")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"x", "y", "draw"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("self member completion missing %q: %+v", want, res.Items)
		}
	}
	selfOff := strings.Index(code, "function(self)") + len("function(")
	h := u.HoverAt(uri, selfOff)
	if h == nil || !strings.Contains(h.Markdown, "self") {
		t.Fatalf("self parameter hover = %+v", h)
	}
	xUseOff := strings.Index(code, "self.x") + len("self.")
	xh := u.HoverAt(uri, xUseOff)
	if xh == nil || !strings.Contains(xh.Markdown, "number") {
		t.Fatalf("self.x hover = %+v", xh)
	}
}

func TestTableAssignedAndFunctionStmtSelfCompletion(t *testing.T) {
	uri := source.FileURI("/cart/tableself2.lua")
	code := `player = { x = 64 }
player.draw = function(self)
  self.
end
function player.update(self)
  self.
end
`
	u := analyzeSource(t, uri, []byte(code), nil)
	first := strings.Index(code, "  self.") + len("  self.")
	res := u.CompleteAt(uri, first)
	for _, want := range []string{"x", "draw"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("assigned method self completion missing %q: %+v", want, res.Items)
		}
	}
	if hasCompletion(res.Items, "update") {
		t.Fatalf("future member leaked into assigned method self completion: %+v", res.Items)
	}
	second := strings.LastIndex(code, "  self.") + len("  self.")
	res = u.CompleteAt(uri, second)
	for _, want := range []string{"x", "draw", "update"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("function stmt self completion missing %q: %+v", want, res.Items)
		}
	}
}

func TestLocalTableFieldSelfCompletion(t *testing.T) {
	uri := source.FileURI("/cart/tableself3.lua")
	code := `local player = {
  x = 64,
  draw = function(self)
    self.
  end,
}
`
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "self.") + len("self.")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"x", "draw"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("local table self completion missing %q: %+v", want, res.Items)
		}
	}
}

func TestAnonymousTableSelfCompletion(t *testing.T) {
	uri := source.FileURI("/cart/tableself4.lua")
	code := `local function make()
  return {
    x = 64,
    draw = function(self)
      self.
    end,
  }
end
`
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "self.") + len("self.")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"x", "draw"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("anonymous table self completion missing %q: %+v", want, res.Items)
		}
	}
}

func TestScreenshotTableSelfCompletion(t *testing.T) {
	uri := source.FileURI("/cart/screenshot.lua")
	code := `player = {
  x = 64,
  y = 64,
  draw = function(self)
    spr(0, 0, self.x, self.)
  end,
}
`
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "self.)") + len("self.")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"x", "y", "draw"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("screenshot self completion missing %q: %+v", want, res.Items)
		}
	}
}
