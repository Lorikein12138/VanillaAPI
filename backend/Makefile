.PHONY: build generate test test-unit test-postgres test-integration test-e2e

VERSION ?= $(shell ./scripts/resolve-version.sh)
LDFLAGS ?= -s -w -X main.Version=$(VERSION)

build:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -trimpath -o bin/server ./cmd/server

generate:
	go generate ./ent
	go generate ./cmd/server

test:
	go test ./...
	golangci-lint run ./...

test-unit:
	go test -tags=unit ./...

# Required database cases use the postgres tag and the TestPostgres prefix.
# Include unit-tagged helpers while running only the database tests.
test-postgres:
	@test -n "$$CHANNEL_DETECTION_TEST_DSN" || { echo "Set CHANNEL_DETECTION_TEST_DSN to an isolated PostgreSQL database."; exit 1; }
	@status=0; \
	output=$$(go test -tags=unit,postgres -count=1 -v ./internal/repository -run '^TestPostgres' 2>&1) || status=$$?; \
	printf '%s\n' "$$output"; \
	test "$$status" -eq 0 || exit "$$status"; \
	printf '%s\n' "$$output" | grep -q '^--- PASS: TestPostgres' || { echo "No PostgreSQL integration test passed."; exit 1; }; \
	if printf '%s\n' "$$output" | grep -q '^[[:space:]]*--- SKIP:'; then echo "A PostgreSQL integration test was skipped."; exit 1; fi

test-integration:
	go test -tags=integration ./...

test-e2e:
	./scripts/e2e-test.sh

test-e2e-local:
	go test -tags=e2e -v -timeout=300s ./internal/integration/...
