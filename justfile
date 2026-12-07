set shell := ["bash", "-euo", "pipefail", "-c"]

build:
    go build -o bin/sqlc-gen-paginate .

wasm:
    GOOS=wasip1 GOARCH=wasm go build -trimpath -o bin/sqlc-gen-paginate.wasm .
    sha256sum bin/sqlc-gen-paginate.wasm

check-wasm: wasm
    #!/usr/bin/env bash
    set -euo pipefail

    fixture="{{justfile_directory()}}/internal/e2e"
    wasm="{{justfile_directory()}}/bin/sqlc-gen-paginate.wasm"
    checksum=$(sha256sum "$wasm" | cut -d ' ' -f 1)
    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    cp -R "$fixture/schema.sql" "$fixture/queries" "$fixture/sqlc.yaml" "$work/"

    cd "$work"
    cat > sqlc.paginate.yaml <<EOF
    version: "2"
    plugins:
      - name: paginate
        wasm:
          url: "file://$wasm"
          sha256: "$checksum"
    sql:
      - engine: postgresql
        schema: schema.sql
        queries: queries/
        codegen:
          - plugin: paginate
            out: "."
            options:
              package: e2e
    EOF
    SQLCCACHE="$work/.sqlc-cache" sqlc generate -f sqlc.paginate.yaml
    sqlc generate
    diff -r -x .sqlc-cache -x schema.sql -x queries \
        -x 'sqlc*.yaml' -x '*_test.go' "$fixture" "$work"

generate-e2e: build
    cd internal/e2e && PATH="{{justfile_directory()}}/bin:$PATH" sqlc generate -f sqlc.paginate.yaml && sqlc generate

test:
    go test ./...

test-cases:
    go test -run TestCases ./...

update-cases:
    go test -run TestCases -update .

test-integration:
    #!/usr/bin/env bash
    set -euo pipefail

    container=$(docker run -d --rm --name "sqlc-gen-paginate-test-$$" \
        -e POSTGRES_PASSWORD=x -p 127.0.0.1::5432 postgres:18-alpine)
    trap 'docker stop "$container" >/dev/null' EXIT

    address=$(docker port "$container" 5432/tcp)
    port=${address##*:}
    dsn="postgres://postgres:x@127.0.0.1:$port/postgres?sslmode=disable"

    deadline=$((SECONDS + 60))
    until docker exec "$container" pg_isready -q -h 127.0.0.1 -U postgres -d postgres &&
          PGCONNECT_TIMEOUT=2 psql "$dsn" -XAtqc 'SELECT 1' >/dev/null 2>&1; do
        if (( SECONDS >= deadline )); then
            docker logs "$container" >&2
            exit 1
        fi
        sleep 1
    done

    TEST_DATABASE_URL="$dsn" go test -count=1 ./...
