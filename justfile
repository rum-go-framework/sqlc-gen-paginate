set shell := ["bash", "-euo", "pipefail", "-c"]

build:
    go build -o bin/sqlc-gen-paginate .

generate-e2e: build
    cd internal/e2e && PATH="{{justfile_directory()}}/bin:$PATH" sqlc generate -f sqlc.paginate.yaml && sqlc generate

test:
    go test ./...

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
