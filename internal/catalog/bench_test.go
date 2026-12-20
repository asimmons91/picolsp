package catalog

import "testing"

func BenchmarkCatalogLoad(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := loadFS(embeddedFS, "data"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCatalogLookup(b *testing.B) {
	c := Default()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if c.Lookup("spr") == nil {
			b.Fatal("missing spr")
		}
	}
}
