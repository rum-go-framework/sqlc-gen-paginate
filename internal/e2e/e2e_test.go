package e2e

import (
	"context"
	"embed"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rum-go-framework/db/dbtest"
	"github.com/rum-go-framework/page"
)

//go:embed schema.sql
var schema embed.FS

const (
	pageSize            = 7
	smallShop     int64 = 1
	largeShop     int64 = 2
	smallShopRows       = 151
)

func seedProducts(t *testing.T, rows int) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t, schema)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
		INSERT INTO products (id, shop_id, name, price, created_at, note)
		SELECT n,
			CASE
				WHEN n <= $1 THEN 1
				WHEN n <= $1 + 25000 THEN 2
				ELSE 3 + n % 18
			END,
			'product-' || (n % 5),
			n % 9 + 0.25,
			TIMESTAMPTZ '2026-01-01 00:00:00+00' + (n % 11) * INTERVAL '1 day',
			CASE WHEN n % 3 = 0 THEN 'note-' || n END
		FROM generate_series(1, $2::integer) AS series(n)
	`, smallShopRows, rows)
	if err != nil {
		t.Fatalf("seed products: %v", err)
	}
	if _, err := pool.Exec(ctx, "ANALYZE products"); err != nil {
		t.Fatalf("analyze products: %v", err)
	}
	return pool
}

func TestShopPagination(t *testing.T) {
	pool := seedProducts(t, 50_000)
	q := New(pool)

	for _, desc := range []bool{false, true} {
		for _, sort := range []ListProductsSort{ListProductsSortPrice, ListProductsSortName} {
			t.Run("ListProducts/"+string(sort)+"/"+directionName(desc), func(t *testing.T) {
				arg := ListProductsCountParams{ShopID: smallShop}
				want := expectedRows[ListProductsPageRow](t, pool,
					"SELECT * FROM products WHERE shop_id = $1"+orderBy(string(sort), desc), smallShop)
				total, err := q.ListProductsTotal(t.Context(), arg)
				if err != nil {
					t.Fatalf("count products: %v", err)
				}
				checkPagination(t, sort, desc, total, want,
					func(ctx context.Context, req page.Request[ListProductsSort, ListProductsPageRow]) ([]ListProductsPageRow, error) {
						return q.ListProductsPage(ctx, arg, req, total)
					})
			})
		}
		for _, filter := range []struct {
			name  string
			price pgtype.Numeric
		}{
			{name: "null"},
			{name: "min_price", price: numeric(t, "4.25")},
		} {
			t.Run("ListProductSummaries/price/"+directionName(desc)+"/"+filter.name, func(t *testing.T) {
				arg := ListProductSummariesCountParams{ShopID: smallShop, MinPrice: filter.price}
				want := expectedRows[ListProductSummariesPageRow](t, pool,
					"SELECT id, name, price FROM products WHERE shop_id = $1 AND ($2::numeric IS NULL OR price >= $2)"+
						orderBy("price", desc), smallShop, filter.price)
				total, err := q.ListProductSummariesTotal(t.Context(), arg)
				if err != nil {
					t.Fatalf("count product summaries: %v", err)
				}
				checkPagination(t, ListProductSummariesSortPrice, desc, total, want,
					func(ctx context.Context, req page.Request[ListProductSummariesSort, ListProductSummariesPageRow]) ([]ListProductSummariesPageRow, error) {
						return q.ListProductSummariesPage(ctx, arg, req, total)
					})
			})
		}
	}

	t.Run("EXPLAIN", func(t *testing.T) {
		checkProductPlans(t, pool)
	})
}

func TestAllProductsPagination(t *testing.T) {
	pool := seedProducts(t, smallShopRows)
	q := New(pool)
	for _, desc := range []bool{false, true} {
		t.Run("created_at/"+directionName(desc), func(t *testing.T) {
			want := expectedRows[ListAllProductsPageRow](t, pool,
				"SELECT * FROM products"+orderBy("created_at", desc))
			total, err := q.ListAllProductsTotal(t.Context())
			if err != nil {
				t.Fatalf("count all products: %v", err)
			}
			checkPagination(t, ListAllProductsSortCreatedAt, desc, total, want,
				func(ctx context.Context, req page.Request[ListAllProductsSort, ListAllProductsPageRow]) ([]ListAllProductsPageRow, error) {
					return q.ListAllProductsPage(ctx, req, total)
				})
		})
	}
}

func numeric(t *testing.T, value string) pgtype.Numeric {
	t.Helper()
	var n pgtype.Numeric
	if err := n.Scan(value); err != nil {
		t.Fatalf("scan numeric %q: %v", value, err)
	}
	return n
}

func directionName(desc bool) string {
	if desc {
		return "desc"
	}
	return "asc"
}

func orderBy(column string, desc bool) string {
	direction := " " + directionName(desc)
	return " ORDER BY " + column + direction + ", id" + direction
}

func expectedRows[K any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) []K {
	t.Helper()
	rows, err := pool.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("query expected order: %v", err)
	}
	want, err := pgx.CollectRows(rows, pgx.RowToStructByPos[K])
	if err != nil {
		t.Fatalf("collect expected rows: %v", err)
	}
	return want
}

func checkPagination[S ~string, K any](t *testing.T, sort S, desc bool, total page.Total, want []K,
	fetch func(context.Context, page.Request[S, K]) ([]K, error),
) {
	t.Helper()
	if total.Capped || total.Rows != int64(len(want)) {
		t.Fatalf("total = %+v, want exactly %d rows", total, len(want))
	}
	last := (len(want) + pageSize - 1) / pageSize
	middle := last / 2
	if middle-2 <= 1 || middle+2 >= last {
		t.Fatalf("fixture has %d pages, too few for four anchored jumps", last)
	}
	// Page numbers are carried in tokens starting from the initial request.
	first := page.Request[S, K]{Limit: pageSize, Sort: sort, Desc: desc, Page: 1}
	load := func(req page.Request[S, K], number int) page.Result[K] {
		t.Helper()
		rows, err := fetch(t.Context(), req)
		if err != nil {
			t.Fatalf("fetch page %d: %v", number, err)
		}
		result, err := page.Build(rows, req, total, func(row K) K { return row })
		if err != nil {
			t.Fatalf("build page %d: %v", number, err)
		}
		if result.Page != number {
			t.Fatalf("page number = %d, want %d", result.Page, number)
		}
		wantItems := want[(number-1)*pageSize : min(number*pageSize, len(want))]
		if !reflect.DeepEqual(result.Items, wantItems) {
			t.Fatalf("page %d items = %+v, want %+v", number, result.Items, wantItems)
		}
		if (result.Prev != "") != (number > 1) || (result.Next != "") != (number < last) {
			t.Fatalf("page %d of %d: has Prev = %t, has Next = %t", number, last, result.Prev != "", result.Next != "")
		}
		return result
	}
	parse := func(token string) page.Request[S, K] {
		t.Helper()
		req, err := page.ParseToken[S, K](token)
		if err != nil {
			t.Fatalf("parse page token: %v", err)
		}
		return req
	}

	req := first
	var mid page.Result[K]
	forward := make([]K, 0, len(want))
	for number := 1; number <= last; number++ {
		result := load(req, number)
		forward = append(forward, result.Items...)
		if number == middle {
			mid = result
		}
		if result.Next != "" {
			req = parse(result.Next)
		}
	}
	if !reflect.DeepEqual(forward, want) {
		t.Fatalf("forward walk returned %d rows out of order or incomplete (want %d)", len(forward), len(want))
	}

	req = page.Request[S, K]{Limit: pageSize, Sort: sort, Desc: desc, Last: true}
	backward := make([][]K, 0, last)
	for number := last; number >= 1; number-- {
		result := load(req, number)
		backward = append(backward, result.Items)
		if result.Prev != "" {
			req = parse(result.Prev)
		}
	}
	if !reflect.DeepEqual(backward[0], forward[(last-1)*pageSize:]) {
		t.Fatal("last page differs between forward and backward walks")
	}
	slices.Reverse(backward)
	if got := slices.Concat(backward...); !reflect.DeepEqual(got, want) {
		t.Fatalf("backward walk returned %d rows out of order or incomplete (want %d)", len(got), len(want))
	}

	for _, delta := range []int{-2, -1, 1, 2} {
		target := middle + delta
		i := slices.IndexFunc(mid.Links, func(link page.Link) bool { return link.Page == target })
		if i < 0 {
			t.Fatalf("page %d is missing a numbered link to page %d", middle, target)
		}
		jump := parse(mid.Links[i].Token)
		if (jump.Before != nil) != (delta < 0) || (jump.After != nil) != (delta > 0) {
			t.Fatalf("link from page %d to %d has the wrong anchor direction", middle, target)
		}
		load(jump, target)
	}

	absolute := first
	absolute.Page = middle + 3
	absolute.Skip = (absolute.Page - 1) * pageSize
	load(absolute, absolute.Page)
}

type planNode struct {
	Type  string     `json:"Node Type"`
	Plans []planNode `json:"Plans"`
}

func (n planNode) nodeTypes() []string {
	types := []string{n.Type}
	for _, child := range n.Plans {
		types = append(types, child.nodeTypes()...)
	}
	return types
}

func checkProductPlans(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	const anchorID int64 = 12_500
	var price pgtype.Numeric
	var name string
	err := pool.QueryRow(t.Context(), "SELECT price, name FROM products WHERE shop_id = $1 AND id = $2",
		largeShop, anchorID).Scan(&price, &name)
	if err != nil {
		t.Fatalf("read EXPLAIN anchor: %v", err)
	}

	// Arguments follow the placeholder order in the sqlc-generated constants.
	first := []any{largeShop, int32(0), int32(pageSize + 1)}
	priceSeek := []any{largeShop, price, anchorID, int32(0), int32(pageSize + 1)}
	nameSeek := []any{largeShop, name, anchorID, int32(0), int32(pageSize + 1)}
	for _, tc := range []struct {
		name string
		sql  string
		args []any
	}{
		{"PriceAsc", listProductsByPriceAsc, first},
		{"PriceDesc", listProductsByPriceDesc, first},
		{"PriceAscSeek", listProductsByPriceAscSeek, priceSeek},
		{"PriceDescSeek", listProductsByPriceDescSeek, priceSeek},
		{"NameAsc", listProductsByNameAsc, first},
		{"NameDesc", listProductsByNameDesc, first},
		{"NameAscSeek", listProductsByNameAscSeek, nameSeek},
		{"NameDescSeek", listProductsByNameDescSeek, nameSeek},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw []byte
			if err := pool.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+tc.sql, tc.args...).Scan(&raw); err != nil {
				t.Fatalf("explain query: %v", err)
			}
			var plans []struct{ Plan planNode }
			if err := json.Unmarshal(raw, &plans); err != nil {
				t.Fatalf("decode plan: %v", err)
			}
			if len(plans) != 1 || plans[0].Plan.Type == "" {
				t.Fatalf("expected one EXPLAIN plan, got %s", raw)
			}
			types := plans[0].Plan.nodeTypes()
			t.Logf("EXPLAIN nodes, root first: %v", types)
			if slices.Contains(types, "Sort") || slices.Contains(types, "Incremental Sort") {
				t.Fatalf("unexpected sort in plan: %s", raw)
			}
			if !slices.Contains(types, "Index Scan") && !slices.Contains(types, "Index Only Scan") {
				t.Fatalf("expected an index scan: %s", raw)
			}
		})
	}
}
