package main

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/jinzhu/inflection"
	"github.com/sqlc-dev/plugin-sdk-go/plugin"
	"github.com/sqlc-dev/plugin-sdk-go/sdk"
)

func modelName(req *plugin.GenerateRequest, query *plugin.Query) (string, bool) {
	catalog := req.GetCatalog()
	defaultSchema := catalog.GetDefaultSchema()
	columns := query.GetColumns()
	for _, schema := range catalog.GetSchemas() {
		schemaName := schema.GetName()
		if schemaName == "pg_catalog" || schemaName == "information_schema" {
			continue
		}
		for _, table := range schema.GetTables() {
			tableColumns := table.GetColumns()
			if len(tableColumns) != len(columns) {
				continue
			}
			name := table.GetRel().GetName()
			tableID := &plugin.Identifier{Schema: schemaName, Name: name}
			matches := true
			for i, column := range columns {
				tableColumn := tableColumns[i]
				// The plugin has SQL type metadata, while sqlc compares Go types.
				if column.GetName() != tableColumn.GetName() ||
					castType(column.GetType()) != castType(tableColumn.GetType()) ||
					column.GetNotNull() != tableColumn.GetNotNull() ||
					column.GetIsArray() != tableColumn.GetIsArray() ||
					column.GetArrayDims() != tableColumn.GetArrayDims() ||
					!sdk.SameTableName(column.GetTable(), tableID, defaultSchema) {
					matches = false
					break
				}
			}
			if matches {
				if schemaName != defaultSchema {
					name = schemaName + "_" + name
				}
				return goName(singularTableName(name)), true
			}
		}
	}
	return "", false
}

func singularTableName(name string) string {
	switch strings.ToLower(name) {
	case "campus", "meta":
		return name
	case "calories":
		return "calorie"
	case "waves":
		return "wave"
	case "metadata":
		return "metadata"
	default:
		return inflection.Singular(name)
	}
}

func renderGo(pkg string, queries []paginationQuery) ([]byte, error) {
	var out strings.Builder
	fmt.Fprintf(&out, "// %s\n\npackage %s\n", generatedHeader, pkg)
	if len(queries) != 0 {
		out.WriteString(`
import (
	"context"
	"fmt"

	"github.com/rum-go-framework/page"
)

const paginateCountCap = 10000
`)
		for _, query := range queries {
			writePage(&out, query)
			writeTotal(&out, query)
		}
	}
	source, err := format.Source([]byte(out.String()))
	if err != nil {
		return nil, fmt.Errorf("format paginate_gen.go: %w", err)
	}
	return source, nil
}

func writePage(out *strings.Builder, query paginationQuery) {
	name := query.name
	fmt.Fprintf(out, "\ntype %sSort string\n\nconst (\n", name)
	for _, field := range query.fields {
		fmt.Fprintf(out, "%sSort%s %sSort = %q\n", name, field.goName, name, field.column.GetName())
	}
	fmt.Fprintf(out, `)

// %[1]sPageRow is the row type shared by every %[1]s page variant.
type %[1]sPageRow = %[2]s

// %[1]sPage returns up to req.FetchLimit(total) rows in fetch order, ready for page.Build.
func (q *Queries) %[1]sPage(ctx context.Context,`, name, query.rowType)
	if len(query.params) != 0 {
		fmt.Fprintf(out, " arg %sCountParams,", name)
	}
	fmt.Fprintf(out, `
	req page.Request[%[1]sSort, %[1]sPageRow], total page.Total) ([]%[1]sPageRow, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	limit, offset := int32(req.FetchLimit(total)), int32(req.Skip)
	key := req.Anchor()
	switch req.Sort {
`, name)
	for _, field := range query.fields {
		fmt.Fprintf(out, "case %sSort%s:\nswitch {\n", name, field.goName)
		for _, variant := range [...]struct {
			branch string
			suffix string
			seek   bool
		}{
			{branch: "case key == nil && req.Ascending():", suffix: "Asc"},
			{branch: "case key == nil:", suffix: "Desc"},
			{branch: "case req.Ascending():", suffix: "AscSeek", seek: true},
			{branch: "default:", suffix: "DescSeek", seek: true},
		} {
			fmt.Fprintln(out, variant.branch)
			writeVariantCall(out, query, field, variant.suffix, variant.seek)
		}
		out.WriteString("}\n")
	}
	out.WriteString(`	}
	return nil, fmt.Errorf("%w: unknown sort %q", page.ErrInvalid, req.Sort)
}
`)
}

func writeVariantCall(out *strings.Builder, query paginationQuery, field paginationField, suffix string, seek bool) {
	method := query.name + "By" + field.goName + suffix
	convert := !query.matchesModel && method+"Row" != query.rowType
	if convert {
		out.WriteString("rows, err := ")
	} else {
		out.WriteString("return ")
	}
	fmt.Fprintf(out, "q.%s(ctx, %sParams{", method, method)
	for _, param := range query.params {
		fmt.Fprintf(out, "%[1]s: arg.%[1]s, ", param.goName)
	}
	if seek {
		fmt.Fprintf(out, "PageKey%[1]s: key.%[1]s, ", field.goName)
		if field.column.GetName() != query.tieBreaker.column.GetName() {
			fmt.Fprintf(out, "PageKey%[1]s: key.%[1]s, ", query.tieBreaker.goName)
		}
	}
	out.WriteString("PageLimit: limit, PageOffset: offset})\n")
	if convert {
		fmt.Fprintf(out, `	if err != nil {
		return nil, err
	}
	out := make([]%[1]sPageRow, len(rows))
	for i, r := range rows {
		out[i] = %[1]sPageRow(r)
	}
	return out, nil
`, query.name)
	}
}

func writeTotal(out *strings.Builder, query paginationQuery) {
	fmt.Fprintf(out, `
// %[1]sTotal counts the rows of %[1]s up to paginateCountCap.
func (q *Queries) %[1]sTotal(ctx context.Context`, query.name)
	countArg := "paginateCountCap+1"
	if len(query.params) != 0 {
		fmt.Fprintf(out, ", arg %sCountParams", query.name)
		countArg = "arg"
	}
	out.WriteString(") (page.Total, error) {\n")
	if len(query.params) != 0 {
		out.WriteString("arg.PageCap = paginateCountCap + 1\n")
	}
	fmt.Fprintf(out, `	n, err := q.%sCount(ctx, %s)
	if err != nil {
		return page.Unknown, err
	}
	if n > paginateCountCap {
		return page.Total{Rows: paginateCountCap, Capped: true}, nil
	}
	return page.Total{Rows: n}, nil
}
`, query.name, countArg)
}
