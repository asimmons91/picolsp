package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
)

func BenchmarkAnalyzeMaxCart(b *testing.B) {
	code := strings.Repeat("a=1\n", 2730) + "--" + strings.Repeat("x", 54615-3) + "\n"
	data := cartFile(code)
	root := assembly.Root{Kind: assembly.RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: data}
	b.ReportAllocs()
	b.SetBytes(int64(len(code)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		u := Analyze(root, assembly.OSResolver{}, config.Default())
		if u.Tokens.Total == 0 || u.Assembled == nil {
			b.Fatal("analysis failed")
		}
	}
}
