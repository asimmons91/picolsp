package assembly

import (
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func maxCartData(code string) []byte {
	return []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code)
}

func BenchmarkAssembleMaxCart(b *testing.B) {
	// ~65k chars: 2730 token lines plus comment padding to the character limit.
	code := strings.Repeat("a=1\n", 2730)
	code += "--" + strings.Repeat("x", 54615-3) + "\n"
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: maxCartData(code)}
	b.ReportAllocs()
	b.SetBytes(int64(len(code)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a := Assemble(root, OSResolver{})
		if len(a.Text) == 0 {
			b.Fatal("empty assembly")
		}
	}
}

func BenchmarkAssembleIncludeHeavy(b *testing.B) {
	files := map[string][]byte{}
	var main strings.Builder
	for i := 0; i < 200; i++ {
		name := fmt.Sprintf("lib%03d.lua", i)
		files["/cart/"+name] = []byte("x=" + fmt.Sprint(i) + "\n")
		fmt.Fprintf(&main, "#include %s\n", name)
	}
	main.WriteString("a=1")
	fs := &mockFS{files: files}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: maxCartData(main.String())}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a := Assemble(root, fs)
		if len(a.Contributors) != 201 {
			b.Fatalf("contributors = %d", len(a.Contributors))
		}
	}
}

func BenchmarkSourceMapLookup(b *testing.B) {
	files := map[string][]byte{}
	var main strings.Builder
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("lib%03d.lua", i)
		files["/cart/"+name] = []byte(strings.Repeat("x=1\n", 20))
		fmt.Fprintf(&main, "#include %s\n", name)
	}
	fs := &mockFS{files: files}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: maxCartData(main.String())}
	a := Assemble(root, fs)
	libURI := source.FileURI("/cart/lib050.lua")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		off := (i * 97) % len(a.Text)
		_, _ = a.Map.FlatToOrigin(off)
		_ = a.Map.OriginToFlat(libURI, i%60)
		_ = a.Map.SegmentsForOrigin(libURI)
	}
}
