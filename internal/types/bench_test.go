package types

import (
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/parser"
)

func maxCartCode() []byte {
	var b strings.Builder
	b.WriteString("---@class Entity\n---@field x number\n---@field y number\n")
	for i := 0; i < 220; i++ {
		fmt.Fprintf(&b, "---@type Entity\nlocal e%d = { x = %d, y = %d }\n", i, i, i)
		fmt.Fprintf(&b, "local function move%d(e, dx)\n  e.x += dx\n  return e.x + e.y\nend\n", i)
		fmt.Fprintf(&b, "move%d(e%d, 1)\n", i, i)
	}
	for len(b.String()) < 50000 {
		b.WriteString("local q = 1 + 2\n")
	}
	return []byte(b.String())
}

func metaHeavyEnv(b *testing.B) *Env {
	b.Helper()
	var metas []MetaSource
	for i := 0; i < 30; i++ {
		var sb strings.Builder
		sb.WriteString("---@meta\n")
		for j := 0; j < 20; j++ {
			fmt.Fprintf(&sb, "---@class C%d_%d\n---@field value number\n", i, j)
			fmt.Fprintf(&sb, "---@param x C%d_%d\n---@return number\nfunction f%d_%d(x) end\n", i, j, i, j)
		}
		metas = append(metas, MetaSource{URI: fmt.Sprintf("file:///meta/m%d.lua", i), Source: []byte(sb.String())})
	}
	env, _ := BuildEnvironment(catalog.Default(), metas)
	return env
}

func BenchmarkTypeCheckMaxCart(b *testing.B) {
	code := maxCartCode()
	tree := parser.Parse(code)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Check(CheckOptions{Tree: tree, Catalog: catalog.Default(), EmitDiagnostics: true})
	}
}

func BenchmarkTypeCheckMetaHeavy(b *testing.B) {
	env := metaHeavyEnv(b)
	code := []byte("---@type C1_1\nlocal v = { value = 1 }\nlocal n = f1_1(v) + 1\n")
	tree := parser.Parse(code)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Check(CheckOptions{Tree: tree, Env: env, Catalog: catalog.Default(), EmitDiagnostics: true})
	}
}
