.PHONY: build generate test test-unit test-postgres test-repository test-gateway test-integration test-e2e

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

# Run the tagged migrations and the scoped admin cases against isolated fixtures.
test-postgres:
	python3 scripts/ci_tests.py postgres

test-repository:
	python3 scripts/ci_tests.py repository

test-gateway:
	python3 scripts/ci_tests.py gateway

test-integration:
	go test -tags=integration ./...

test-e2e:
	./scripts/e2e-test.sh

test-e2e-local:
	go test -tags=e2e -v -timeout=300s ./internal/integration/...
