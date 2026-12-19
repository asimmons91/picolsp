package parser

import (
	"sync"
	"testing"

	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lexer"
)

func TestConcurrentFrontEndCalls(t *testing.T) {
	valid := []byte("function f(a,...)\n if (a) then return ... end\nend\nx=f(1,2)\n")
	invalid := []byte("if (true) and (false) a=1\n?1,\nlocal a, = 1")
	wantTokens := counting.CountTokens(lexer.Lex(valid).Tokens).Total
	wantChars := counting.CountChars(valid)
	if len(Parse(valid).Diagnostics) != 0 {
		t.Fatal("valid concurrency sample had diagnostics")
	}
	if len(Parse(invalid).Diagnostics) == 0 {
		t.Fatal("invalid concurrency sample had no diagnostics")
	}
	const workers = 8
	const iterations = 40
	errs := make(chan string, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				lexed := lexer.Lex(valid)
				if got := counting.CountTokens(lexed.Tokens).Total; got != wantTokens {
					errs <- "concurrent token count mismatch"
					return
				}
				tree := Parse(valid)
				if got := counting.CountTokens(tree.Tokens).Total; got != wantTokens {
					errs <- "concurrent parsed token count mismatch"
					return
				}
				if got := counting.CountChars(valid); got != wantChars {
					errs <- "concurrent char count mismatch"
					return
				}
				if len(tree.Diagnostics) != 0 {
					errs <- "concurrent valid parse reported diagnostics"
					return
				}
				if len(Parse(invalid).Diagnostics) == 0 {
					errs <- "concurrent invalid parse reported no diagnostics"
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
