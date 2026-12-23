package luacats

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func FuzzLuaCATS(f *testing.F) {
	seeds := []string{
		"---@param x number\nfunction f(x) end",
		"---@class Vec: Base\n---@field x number\n---@field y? string",
		"---@alias Color 0|1|2\n---@enum State\n---@field idle number",
		"---@type fun(a: number, ...: any): boolean, string\nlocal f",
		"---@overload fun(a: number): number\n---@return number",
		"---@diagnostic disable-next-line: undefined-global\nlocal x = 1",
		"---@generic T: number\n---@param x T\n---@return T",
		"---@cast x string?",
		"---@meta",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	for _, pattern := range []string{
		"../../testdata/types/*/*.lua",
		"../../testdata/meta/*/*.lua",
		"../../internal/catalog/data/*.lua",
	} {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			if data, err := os.ReadFile(path); err == nil {
				f.Add(data)
			}
		}
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		// None of the annotation/type entry points may panic on arbitrary input.
		_, _ = ParseDefinitionFile("fuzz.lua", src)
		_, _ = ParseType(string(src))
		doc := ParseDocText(strings.Split(string(src), "\n"), source.Span{Start: 0, End: len(src)})
		if doc != nil {
			for _, tag := range doc.Tags {
				_, _ = ParseParamTag(tag)
				_, _ = ParseReturnTag(tag)
				_, _ = ParseFieldTag(tag)
				_, _ = ParseClassTag(tag)
				_, _ = ParseAliasTag(tag)
				_, _ = ParseEnumTag(tag)
				_, _ = ParseCastTag(tag)
				_, _ = ParseOverloadTag(tag)
				_, _ = ParseTypeTag(tag)
			}
		}
	})
}
