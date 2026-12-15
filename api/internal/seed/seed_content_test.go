package seed

import (
	"context"
	"testing"

	"mpt/api/internal/store"
	"mpt/api/internal/testdb"
)

func TestSeedContent(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := seedContent(ctx, tx, store.New(tx), Options{SitePath: "../../../web/data/site.json"}); err != nil {
		t.Fatal(err)
	}
	count := func(table string) int {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	want := map[string]int{"pages": 8, "courses": 17, "products": 8, "news": 1, "collection_items": 2 + 4 + 3 + 3 + 3 + 7, "site_settings": 1}
	for table, n := range want {
		if got := count(table); got != n {
			t.Errorf("%s: %d statt %d", table, got, n)
		}
	}
	var id string
	var price float64
	if err := tx.QueryRow(ctx, `SELECT id, price::float8 FROM products WHERE id = 'p1'`).Scan(&id, &price); err != nil || price != 34.9 {
		t.Errorf("produkt p1: %v %v", err, price)
	}
}
