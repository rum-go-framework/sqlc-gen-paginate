package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rum-go-framework/db/dbtest"
)

var updateCases = flag.Bool("update", false, "refresh pagination regression goldens")

const casePass1 = `version: "2"
plugins:
  - name: paginate
    process:
      cmd: sqlc-gen-paginate
    env: [PATH]
sql:
  - engine: postgresql
    schema: schema.sql
    queries: query.sql
    codegen:
      - plugin: paginate
        out: gen
        options:
          package: gen
`

const casePass2 = `version: "2"
sql:
  - engine: postgresql
    schema: schema.sql
    queries: [query.sql, gen/paginate_gen.sql]
    gen:
      go:
        package: gen
        out: gen
        sql_package: pgx/v5
`

func TestCases(t *testing.T) {
	sqlc, err := exec.LookPath("sqlc")
	if err != nil {
		t.Skipf("sqlc is unavailable on PATH: %v", err)
	}
	bin := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(bin, "sqlc-gen-paginate"), ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build plugin: %v\n%s", err, out)
	}

	const root = "testdata/cases"
	cases, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range cases {
		if entry.IsDir() {
			t.Run(entry.Name(), func(t *testing.T) {
				t.Parallel()
				runCase(t, filepath.Join(root, entry.Name()), sqlc, bin)
			})
		}
	}
}

func runCase(t *testing.T, fixture, sqlc, bin string) {
	t.Helper()
	if note, ok := readCaseMarker(t, fixture, "known_bug.txt"); ok {
		t.Skip(note)
	}
	wantError, errorCase := readCaseMarker(t, fixture, "error.txt")

	// The package can use this module's dependencies in both workspace and
	// standalone mode. Go's ./... traversal ignores testdata.
	work, err := os.MkdirTemp("testdata", "_build-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(work); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"schema.sql", "query.sql"} {
		writeCaseFile(t, filepath.Join(work, name), readCaseFile(t, filepath.Join(fixture, name)))
	}
	writeCaseFile(t, filepath.Join(work, "sqlc.paginate.yaml"), []byte(casePass1))
	writeCaseFile(t, filepath.Join(work, "sqlc.yaml"), []byte(casePass2))

	for _, config := range []string{"sqlc.paginate.yaml", "sqlc.yaml"} {
		cmd := exec.CommandContext(t.Context(), sqlc, "generate", "-f", config)
		cmd.Dir = work
		cmd.Env = append(cmd.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if errorCase {
				if strings.Contains(stderr.String(), wantError) {
					return
				}
				t.Fatalf("%s: %v, want stderr containing %q\n%s", config, err, wantError, stderr.String())
			}
			t.Fatalf("%s: %v\n%s", config, err, stderr.String())
		}
		if config == "sqlc.paginate.yaml" && !errorCase {
			for _, name := range []string{"paginate_gen.sql", "paginate_gen.go"} {
				checkCaseGolden(t, filepath.Join(fixture, name), readCaseFile(t, filepath.Join(work, "gen", name)))
			}
		}
	}
	if errorCase {
		t.Fatalf("both sqlc passes succeeded, want error containing %q", wantError)
	}

	vet := exec.CommandContext(t.Context(), "go", "vet", "./"+filepath.ToSlash(filepath.Join(work, "gen")))
	if out, err := vet.CombinedOutput(); err != nil {
		t.Errorf("vet generated package: %v\n%s", err, out)
	}
	if os.Getenv(dbtest.EnvDSN) != "" {
		if note, ok := readCaseMarker(t, fixture, "noprepare"); ok {
			t.Logf("skipping PostgreSQL PREPARE: %s", note)
		} else {
			prepareCaseSQL(t, fixture, string(readCaseFile(t, filepath.Join(work, "gen", "paginate_gen.sql"))))
		}
	}
}

func readCaseMarker(t *testing.T, fixture, name string) (string, bool) {
	t.Helper()
	path := filepath.Join(fixture, name)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	note := strings.TrimSpace(string(data))
	if note == "" && name != "noprepare" {
		t.Fatalf("%s is empty", path)
	}
	return note, true
}

func readCaseFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeCaseFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkCaseGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *updateCases {
		writeCaseFile(t, path, got)
		return
	}
	want := readCaseFile(t, path)
	if !bytes.Equal(got, want) {
		common := 0
		for common < min(len(got), len(want)) && got[common] == want[common] {
			common++
		}
		line := bytes.Count(want[:common], []byte("\n")) + 1
		t.Fatalf("%s differs from generated output at line %d (run just update-cases to refresh)", path, line)
	}
}

// Use the scanner to avoid matching macros or semicolons inside SQL strings,
// quoted identifiers, and comments.
var caseSQLArg = regexp.MustCompile(`^sqlc\.(?:narg|arg)\(\s*('(?:[^']|'')*'|[a-z_][a-z_0-9]*)\s*\)`)

func prepareCaseSQL(t *testing.T, fixture, sql string) {
	t.Helper()
	ctx := t.Context()
	schema, err := os.ReadFile(filepath.Join(fixture, "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// dbtest applies every .sql file it is given, and the fixture also holds queries.
	pool := dbtest.New(t, fstest.MapFS{"schema.sql": {Data: schema}})
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()

	scanner := sqlScanner{text: sql}
	positions := make(map[string]int)
	var statement strings.Builder
	written := 0
	var pending bool
	for {
		token, err := scanner.next()
		if err != nil {
			t.Fatal(err)
		}
		switch token.kind {
		case tokenEnd:
			if pending {
				t.Fatal("generated SQL ends with an unterminated statement")
			}
			return
		case ';':
			statement.WriteString(sql[written:token.start])
			if _, err := conn.Exec(ctx, "PREPARE paginate_case AS\n"+statement.String()); err != nil {
				t.Fatalf("prepare generated SQL: %v\n%s", err, statement.String())
			}
			if _, err := conn.Exec(ctx, "DEALLOCATE paginate_case"); err != nil {
				t.Fatalf("deallocate generated SQL: %v", err)
			}
			statement.Reset()
			clear(positions)
			written = token.end
			pending = false
		default:
			pending = true
			if token.kind != tokenWord || sql[token.start:token.end] != "sqlc" {
				continue
			}
			match := caseSQLArg.FindStringSubmatch(sql[token.start:])
			if match == nil {
				continue
			}
			name := match[1]
			if strings.HasPrefix(name, "'") {
				name = strings.ReplaceAll(name[1:len(name)-1], "''", "'")
			}
			if positions[name] == 0 {
				positions[name] = len(positions) + 1
			}
			statement.WriteString(sql[written:token.start])
			fmt.Fprintf(&statement, "$%d", positions[name])
			written = token.start + len(match[0])
			scanner.pos = written
		}
	}
}
