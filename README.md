# sqlc-gen-paginate

`sqlc-gen-paginate` generates static PostgreSQL keyset queries from annotated
sqlc queries. sqlc validates the generated SQL and produces typed Go methods
for it. The generated dispatcher selects a query variant at runtime, and
PostgreSQL can seek through a matching index using the cursor key.
Your application builds no SQL at runtime.

## Install

Use sqlc v1.30.0 with the WASM plugin configured in the first generation pass.
Add the `page` module used by the generated Go code.

```sh
go get github.com/rum-go-framework/page
```

## Example

Add one `paginate:` comment to a named `:many` query in `queries/products.sql`.
Each listed column is a separate sort option.

```sql
-- name: ListProducts :many
-- paginate: price, name
SELECT * FROM products WHERE shop_id = @shop_id;
```

`id` is the default tie-breaker. Write `-- paginate: price, name by id`
to make it explicit, or use `by` followed by another result column. The
tie-breaker must be unique within the query result. The plugin checks that
the column exists and is non-null, and you ensure uniqueness.

Use lowercase, unqualified result column names matching `[a-z_][a-z0-9_]*`.
Each sort column and the tie-breaker must appear exactly once in the result.
The sort list must be nonempty and contain no repeated names. The query must
return at least two columns. Leave top-level `ORDER BY`, `LIMIT`, `OFFSET`,
and `FETCH` to the generated queries. The plugin reserves the `page_` prefix
for its own parameters.

## Optional filters

Paginated listings often have optional filters ("all shops" or "shop 5").
In sqlc this needs two things, and missing either one fails silently.

```sql
-- name: ListProducts :many
-- paginate: price, name
SELECT * FROM products
WHERE sqlc.narg(shop_id)::bigint IS NULL OR shop_id = sqlc.narg(shop_id);
```

- `sqlc.narg` makes the Go parameter nullable (`pgtype.Int8`), so the caller
  can pass `{Valid: false}` for "no filter". `@shop_id` is shorthand for
  `sqlc.arg(shop_id)`, not `sqlc.narg`: sqlc then infers nullability from
  the compared column, and against a `NOT NULL` column the parameter is a
  plain `int64` that can never be NULL. Passing `0` filters on `shop_id = 0`.
- `IS NULL OR …` is what turns NULL into "no filter". With `sqlc.narg` alone,
  `shop_id = NULL` is never true and the query returns no rows.

| Base query | Go parameter | NULL means |
| --- | --- | --- |
| `shop_id = @shop_id` | `int64` | cannot be passed |
| `shop_id = sqlc.narg(shop_id)` | `pgtype.Int8` | no rows |
| `sqlc.narg(shop_id)::bigint IS NULL OR shop_id = sqlc.narg(shop_id)` | `pgtype.Int8` | no filter |

The generated variants keep the nullability sqlc chose for the base query,
so `<Query>CountParams` and every variant take the same parameter types.
Indexes still apply: with the parameter value known, Postgres drops the
`IS NULL` branch and seeks the `(shop_id, price, id)` index, also for a
prepared statement executed repeatedly. Should a generic plan ever scan the
whole table, `SET plan_cache_mode = force_custom_plan` restores it.

## Generate in two passes

Put these configs beside `schema.sql` and the `queries/` directory. Both
passes write to the same Go package directory, `store/` in this example.

### Pass 1

Save this as `sqlc.paginate.yaml`. Replace `vX.Y.Z` and `<sha256>` with the
release tag and the SHA-256 of that release's WASM asset. The plugin reads
the handwritten `queries/` directory and emits `paginate_gen.sql` and
`paginate_gen.go` into `store/`.

```yaml
version: "2"
plugins:
  - name: paginate
    wasm:
      url: https://github.com/rum-go-framework/sqlc-gen-paginate/releases/download/vX.Y.Z/sqlc-gen-paginate.wasm
      sha256: "<sha256>"
sql:
  - engine: postgresql
    schema: schema.sql
    queries: queries/
    codegen:
      - plugin: paginate
        out: store
        options:
          package: store
```

### Pass 2

Save this as `sqlc.yaml`. sqlc reads both sets of queries and generates the
Go query methods and types used by the dispatcher.

```yaml
version: "2"
sql:
  - engine: postgresql
    schema: schema.sql
    queries: [queries/, store/paginate_gen.sql]
    gen:
      go:
        package: store
        out: store
        sql_package: pgx/v5
```

### Generation order

Run the plugin pass first. In a Go file beside the two configs, use these
directives for `go generate`.

```go
//go:generate sqlc generate -f sqlc.paginate.yaml
//go:generate sqlc generate
```

For `just generate`, use the same commands in order.

```just
generate:
    sqlc generate -f sqlc.paginate.yaml
    sqlc generate
```

## Generated SQL and Go

### SQL variants

The plugin wraps the base query in a subquery and generates four variants
for each sort field `f`. This table uses the default tie-breaker `id`. Every
variant has a parameterized `LIMIT` and `OFFSET`.

| Suffix | Seek condition | Fetch order | Used for |
| --- | --- | --- | --- |
| `Asc` | None | `ORDER BY f, id` | ASC first page, DESC last page in reverse |
| `Desc` | None | `ORDER BY f DESC, id DESC` | DESC first page, ASC last page in reverse |
| `AscSeek` | `(f, id) > (key_f, key_id)` | `ORDER BY f, id` | ASC forward, DESC backward in reverse |
| `DescSeek` | `(f, id) < (key_f, key_id)` | `ORDER BY f DESC, id DESC` | DESC forward, ASC backward in reverse |

The tie-breaker follows the direction of the sort field. When the sort field
is the tie-breaker itself, the variants order and compare that single column.
Each annotated query also gets one `<Query>Count` query, which counts a
limited subquery regardless of the chosen sort.

### Go API

- `<Query>Sort` is a string type with one constant per sort column, such as
  `ListProductsSortPrice` and `ListProductsSortName`.
- `<Query>PageRow` aliases the sqlc table model when the result matches one,
  or the row type of the first ascending variant otherwise.
- `<Query>Page(ctx, arg, req, total)` accepts a
  `page.Request[<Query>Sort, <Query>PageRow]` and a `page.Total`. It returns
  `([]<Query>PageRow, error)` with up to `req.FetchLimit(total)` rows in fetch
  order.
- `<Query>Total(ctx, arg)` returns `(page.Total, error)`. Pass the same total
  to `Page` and `page.Build`. Use `page.Unknown` when skipping the count.

For queries with base parameters, `arg` is the sqlc-generated
`<Query>CountParams`. Set the base parameters on it. `Total` sets the count
limit internally. For parameterless base queries, both methods omit `arg`.

## Fetch and build

Pagination belongs in the application's read service. The application owns
the sort type, cursor key type, and returned DTO. The PostgreSQL adapter
converts cursor keys into sqlc row values for `Page` and converts fetched
rows into DTOs. `page.Build` uses `keyOf` to derive application keys and
produce navigation cursors.

This example exposes `name` sorting over the `ListProducts` query above.
It assumes `shop_id` and `id` are `bigint` and `name` is non-null `text`.

```go
package catalog

import (
	"context"
	"net/url"

	"example.com/shop/store"
	"github.com/rum-go-framework/page"
)

type ProductSort string

const ProductSortName ProductSort = "name"

type ProductKey struct {
	Name string
	ID   int64
}

type ProductView struct {
	ID   int64
	Name string
}

func ListProducts(
	ctx context.Context, q *store.Queries, shopID int64, query url.Values,
) (page.Result[ProductView], error) {
	req, err := page.FromQuery[ProductSort, ProductKey](query,
		page.Sorts[ProductSort]{ProductSortName})
	if err != nil {
		return page.Result[ProductView]{}, err
	}
	arg := store.ListProductsCountParams{ShopID: shopID}
	total, err := q.ListProductsTotal(ctx, arg)
	if err != nil {
		return page.Result[ProductView]{}, err
	}

	toRow := func(key *ProductKey) *store.ListProductsPageRow {
		if key == nil {
			return nil
		}
		return &store.ListProductsPageRow{Name: key.Name, ID: key.ID}
	}
	dbReq := page.Request[store.ListProductsSort, store.ListProductsPageRow]{
		Sort:   store.ListProductsSortName,
		Limit:  req.Limit,
		Desc:   req.Desc,
		After:  toRow(req.After),
		Before: toRow(req.Before),
		Skip:   req.Skip,
		Last:   req.Last,
		Page:   req.Page,
	}
	rows, err := q.ListProductsPage(ctx, arg, dbReq, total)
	if err != nil {
		return page.Result[ProductView]{}, err
	}
	views := make([]ProductView, len(rows))
	for i, row := range rows {
		views[i] = ProductView{ID: row.ID, Name: row.Name}
	}
	keyOf := func(row ProductView) ProductKey {
		return ProductKey{Name: row.Name, ID: row.ID}
	}
	return page.Build(views, req, total, keyOf)
}
```

## Indexes

Create a B-tree index for each sort option with the equality filter columns
first, followed by the sort column and the tie-breaker. For the default
tie-breaker, the order is `(filter cols…, sort_col, id)`.

```sql
CREATE INDEX products_shop_price_id_idx ON products (shop_id, price, id);
CREATE INDEX products_shop_name_id_idx ON products (shop_id, name, id);
```

PostgreSQL can flatten a simple wrapped query and use the index for the
tuple comparison and ordering. The same index supports both directions
because the sort column and tie-breaker change direction together.

A leading `WITH` clause is moved in front of the pagination wrapper because
sqlc cannot resolve CTEs declared inside a subquery.

## Limitations

- Nullable sort columns and tie-breakers are rejected because a comparison
  involving NULL can skip rows.
- Array columns cannot be sort columns or tie-breakers.
- Cursor parameters are cast to the type sqlc reports for the column. For
  computed columns sqlc can be wrong (it types `sum(numeric)` as `bigint`),
  which would truncate the cursor key: cast computed sort columns explicitly,
  e.g. `sum(total)::numeric AS spent`.
- Single-column queries are rejected because sqlc returns a scalar and the
  dispatcher needs a row with named fields.
- Wrapping a `GROUP BY` or `UNION` keeps the pagination correct, but the
  outer seek and order cannot use the underlying table index.
- `rename`, `initialisms`, `emit_exact_table_names`, and per-column
  overrides in `sqlc.yaml` can make the generated Go fail to compile if
  sqlc's names or types differ from what the dispatcher expects.
- `Total` reports at most 10,000 rows. The count query reads up to 10,001
  rows so `Capped` is true only when the actual total exceeds 10,000.

## Errors

The plugin reports these errors during the first pass. Errors associated
with an annotated query include its sqlc query name.

| Error | Cause |
| --- | --- |
| `engine must be postgresql` | The configured engine is unsupported. |
| `decode plugin options` | The options cannot be decoded, for example when `package` is a number. |
| `missing package option` | `options.package` is absent or blank. |
| `multiple paginate comments` | A query has more than one `paginate:` comment. |
| `pagination requires a :many query` | The annotated query uses another sqlc command. |
| `pagination requires at least two result columns` | The result has fewer than two columns. |
| `missing tie-breaker after by` | The annotation ends with `by`. |
| `column … is an array` | A sort column or tie-breaker is an array. |
| `empty paginate field list` | The annotation is empty. |
| `duplicate paginate field` | A sort name appears more than once in the annotation. |
| `invalid column name` | A sort name or tie-breaker is outside the supported identifier syntax. |
| `unknown column` | A sort column or tie-breaker is missing from the result. |
| `column … appears more than once` | A sort column or tie-breaker is ambiguous in the result. |
| `column … is nullable` | sqlc marks a sort column or tie-breaker nullable. |
| `base query contains top-level …` | The base query has `ORDER BY`, `LIMIT`, `OFFSET`, or `FETCH` at the top level. |
| `parameter … uses reserved prefix page_` | A base parameter uses the plugin's prefix. |
| `invalid parameter` | A positional placeholder number cannot be parsed. |
| `no name for parameter` | A placeholder has no matching parameter in sqlc's metadata. |
| `unterminated dollar-quoted string` | The SQL scanner found an unclosed dollar-quoted string. |
| `unterminated quoted literal or identifier` | The SQL scanner found an unclosed quoted literal or identifier. |
| `unterminated block comment` | The SQL scanner found an unclosed block comment. |
| `format paginate_gen.go` | The generated Go has invalid syntax, for example from an invalid package name. |

At runtime, `<Query>Page` returns request validation errors from `page` or
an `unknown sort` error wrapping `page.ErrInvalid`. Both generated methods
propagate query execution errors.

## Development

Build the native process plugin and put it on `PATH` when using a config
with `process: {cmd: sqlc-gen-paginate}`. The e2e pass-1 config uses this
mode, and `just generate-e2e` builds the plugin and sets `PATH` for you.

```sh
just build
export PATH="$PWD/bin:$PATH"
just generate-e2e
```

Use `just test` for Go tests. `just test-integration` needs Docker and the
`psql` client to run against PostgreSQL. `just wasm` builds
`bin/sqlc-gen-paginate.wasm` and prints its checksum. `just check-wasm` uses
sqlc v1.30.0 to regenerate the e2e outputs in a temporary directory and
compare them with the committed files.

### Regression cases

Add a directory under `testdata/cases/` with `schema.sql` and `query.sql`.
For a successful case, run `just update-cases` and review the generated
`paginate_gen.sql` and `paginate_gen.go` goldens. For a rejected query, put
the expected error substring in `error.txt`. Run the cases with
`just test-cases` using sqlc v1.30.0. With `TEST_DATABASE_URL` set, the runner
also prepares the generated statements in PostgreSQL. A `noprepare` file
records why a case skips that check. A `known_bug.txt` file records why a
case is skipped while its expected output stays available for a future fix.
