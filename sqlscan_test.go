package main

import (
	"maps"
	"strings"
	"testing"
)

func TestRewriteParams(t *testing.T) {
	names := map[int]paramName{
		1:  {name: "shop_id"},
		2:  {name: "Weird Name", nullable: true},
		3:  {name: "owner's name"},
		10: {name: "arg_10"},
	}
	for _, tt := range []struct {
		name    string
		text    string
		want    string
		wantErr string
	}{
		{name: "regular string", text: `SELECT '$1''$1', $1`, want: `SELECT '$1''$1', sqlc.arg(shop_id)`},
		{name: "escape string", text: `SELECT E'\'$1', e'\'$1''$1', $1`, want: `SELECT E'\'$1', e'\'$1''$1', sqlc.arg(shop_id)`},
		{name: "quoted identifier", text: `SELECT "$1", "a""$1", $1`, want: `SELECT "$1", "a""$1", sqlc.arg(shop_id)`},
		{name: "bare identifier", text: `SELECT col$1, $1`, want: `SELECT col$1, sqlc.arg(shop_id)`},
		{name: "dollar quotes", text: `SELECT $$ $1 $$, $x$ $1 $x$, $_X1$ $1 $x$ $_X1$, $1`, want: `SELECT $$ $1 $$, $x$ $1 $x$, $_X1$ $1 $x$ $_X1$, sqlc.arg(shop_id)`},
		{name: "line comment", text: "SELECT -- $1\n$1", want: "SELECT -- $1\nsqlc.arg(shop_id)"},
		{name: "line comment at EOF", text: "SELECT $1 -- $1;", want: "SELECT sqlc.arg(shop_id) -- $1;"},
		{name: "nested block comment", text: `SELECT /* /* $1 */ $1 */ $1`, want: `SELECT /* /* $1 */ $1 */ sqlc.arg(shop_id)`},
		{name: "cast and trim", text: " \n SELECT $1::bigint  ; \t\n", want: `SELECT sqlc.arg(shop_id)::bigint`},
		{name: "quoted names", text: `SELECT $2, $3`, want: `SELECT sqlc.narg('Weird Name'), sqlc.arg('owner''s name')`},
		{name: "repeated and multi-digit params", text: `SELECT $10, $1, $10`, want: `SELECT sqlc.arg(arg_10), sqlc.arg(shop_id), sqlc.arg(arg_10)`},
		{name: "unknown parameter", text: `SELECT $4`, wantErr: `no name for parameter $4`},
		{name: "unterminated string", text: `SELECT '$1`, wantErr: "unterminated"},
		{name: "unterminated escape string", text: `SELECT E'abc\`, wantErr: "unterminated"},
		{name: "unterminated quoted identifier", text: `SELECT "$1`, wantErr: "unterminated"},
		{name: "unterminated dollar quote", text: `SELECT $tag$ $1 $TAG$`, wantErr: "unterminated"},
		{name: "unterminated nested comment", text: `SELECT /* /* $1 */`, wantErr: "unterminated"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rewriteParams(tt.text, names)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("rewriteParams() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("rewriteParams() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestAssignParamNames(t *testing.T) {
	for _, tt := range []struct {
		name    string
		params  []queryParam
		want    map[int]paramName
		wantErr string
	}{
		{
			name: "duplicates in number order",
			params: []queryParam{
				{number: 4, columnName: "shop_id"},
				{number: 2, columnName: "shop_id"},
				{number: 3, columnName: "shop_id_3"},
				{number: 1, columnName: "shop_id"},
			},
			want: map[int]paramName{
				1: {name: "shop_id"},
				2: {name: "shop_id_2"},
				3: {name: "shop_id_3"},
				4: {name: "shop_id_4"},
			},
		},
		{
			name: "fallback and nullability",
			params: []queryParam{
				{number: 1},
				{number: 2, columnName: "arg_1", isNamedParam: true},
				{number: 3, columnName: "name", isNamedParam: true, notNull: true},
			},
			want: map[int]paramName{
				1: {name: "arg_1"},
				2: {name: "arg_1_2", nullable: true},
				3: {name: "name"},
			},
		},
		{
			name:    "reserved prefix",
			params:  []queryParam{{number: 1, columnName: "page_size"}},
			wantErr: `name "page_size" uses reserved prefix page_`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := assignParamNames(tt.params)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("assignParamNames() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !maps.Equal(got, tt.want) {
				t.Fatalf("assignParamNames() = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestTopLevelClause(t *testing.T) {
	for _, tt := range []struct {
		name    string
		text    string
		want    string
		wantErr string
	}{
		{name: "order by before limit", text: `SELECT x FROM t oRdEr /* note */ bY x LIMIT 1`, want: "ORDER BY"},
		{name: "limit", text: `SELECT x FROM t LiMiT 1`, want: "LIMIT"},
		{name: "offset", text: `SELECT x FROM t OFFSET 4`, want: "OFFSET"},
		{name: "fetch", text: `SELECT x FROM t FETCH FIRST 1 ROW ONLY`, want: "FETCH"},
		{name: "window", text: `SELECT row_number() OVER (ORDER BY x) FROM t`},
		{name: "cte and subquery", text: `WITH q AS (SELECT x FROM t LIMIT 1) SELECT * FROM (SELECT * FROM q LIMIT 1) AS s`},
		{name: "after subquery", text: `SELECT * FROM (SELECT x FROM t ORDER BY x) AS s OFFSET 2`, want: "OFFSET"},
		{name: "whole words", text: `SELECT limited, order_id, offset_value, fetch$more FROM t`},
		{name: "strings and identifiers", text: `SELECT 'ORDER BY', E'LIMIT', "OFFSET", $$FETCH$$, $tag$LIMIT$tag$`},
		{name: "comments", text: "SELECT 1 /* ORDER BY /* LIMIT */ OFFSET */ -- FETCH"},
		{name: "order alone", text: `SELECT order`},
		{name: "intervening token", text: `SELECT order, by`},
		{name: "unterminated after clause", text: `SELECT x FROM t LIMIT 1 /*`, wantErr: "unterminated"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := topLevelClause(tt.text)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("topLevelClause() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want || found != (tt.want != "") {
				t.Fatalf("topLevelClause() = %q, %t, %v, want %q, %t, nil", got, found, err, tt.want, tt.want != "")
			}
		})
	}
}
