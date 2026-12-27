package cache

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func BenchmarkJSONCacheGet(b *testing.B) {
	c, err := newJSONCache(filepath.Join(b.TempDir(), "cache.json"))
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err := c.Set(string(rune('a'+i)), []byte(`"value-`+string(rune('a'+i))+`"`)); err != nil {
			b.Fatal(err)
		}
	}
	for b.Loop() {
		if _, err := c.Get("k"); err != nil && err != ErrNotFound {
			b.Fatal(err)
		}
	}
}

func BenchmarkJSONCacheGetHit(b *testing.B) {
	c, err := newJSONCache(filepath.Join(b.TempDir(), "cache.json"))
	if err != nil {
		b.Fatal(err)
	}
	if err := c.Set("k", []byte(`"value"`)); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := c.Get("k"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJSONCacheSet(b *testing.B) {
	c, err := newJSONCache(filepath.Join(b.TempDir(), "cache.json"))
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err := c.Set("k"+string(rune('a'+i)), []byte(`"value"`)); err != nil {
			b.Fatal(err)
		}
	}
	for b.Loop() {
		if err := c.Set("k", []byte(`"value"`)); err != nil {
			b.Fatal(err)
		}
	}
}

func newBenchSQLiteCache(b *testing.B) *SQLiteCache {
	b.Helper()
	dbPath := filepath.Join(b.TempDir(), "cache.db")
	db, err := sql.Open("sqlite", cacheSQLiteDSN(dbPath))
	if err != nil {
		b.Fatal(err)
	}
	c, err := newSQLiteCache(db)
	if err != nil {
		_ = db.Close()
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = c.Close() })
	return c
}

func BenchmarkSQLiteCacheSet(b *testing.B) {
	c := newBenchSQLiteCache(b)
	for b.Loop() {
		if err := c.Set("k", []byte(`"value"`)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLiteCacheGet(b *testing.B) {
	c := newBenchSQLiteCache(b)
	if err := c.Set("k", []byte(`"value"`)); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := c.Get("k"); err != nil {
			b.Fatal(err)
		}
	}
}
