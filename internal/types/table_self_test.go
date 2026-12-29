package types

import "testing"

func TestTableFieldSelfInference(t *testing.T) {
	res := checkCode(t, `player = {
  x = 64,
  y = 64,
  draw = function(self)
    local n = self.x + 1
    local bad = self.x + "s"
  end,
}
player.draw = function(self)
  local n = self.x + 1
  local bad = self.x + "s"
end
function player.update(self)
  local n = self.x + 1
  local bad = self.x + "s"
end
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 3 {
		t.Fatalf("table self mismatch count = %d, want 3: %+v", got, res.Diagnostics)
	}
}

func TestTableFieldSelfExpectedTypeAndAnnotationOverride(t *testing.T) {
	res := checkCode(t, `---@class Player
---@field x number
---@field draw fun(self: Player)
---@type Player
local p = {
  x = 1,
  draw = function(self)
    local n = self.x + 1
    local u = self.nope
  end,
}
`)
	if got := countDiag(res, "unknown-field", "nope"); got != 1 {
		t.Fatalf("expected Player self unknown-field count = %d, want 1: %+v", got, res.Diagnostics)
	}
	res = checkCode(t, `local t = {
  x = 1,
  ---@param self {y: string}
  f = function(self)
    local bad = self.y + 1
  end,
}
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("explicit self annotation override = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestTableMetamethodSelfNotInferredFromOwner(t *testing.T) {
	res := checkCode(t, `---@class MT
---@field __call fun(self: MT, x: number)
---@type MT
local mt = {
  __call = function(self, x)
    local v = self.whatever
    return x + 1
  end,
}
`)
	if hasDiag(res, "unknown-field", "whatever") {
		t.Fatalf("metamethod self incorrectly bound to metatable type: %+v", res.Diagnostics)
	}
}
