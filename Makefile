.PHONY: build install test unit e2e fmt lint race check dist help

build:
	go build -trimpath -o bin/gws ./cmd/gws

install:
	go install -trimpath ./cmd/gws

test: unit e2e

unit:
	go test ./...

e2e: build
	python3 tests/workflow.py

fmt:
	gofmt -w cmd internal sdk skills

lint:
	@files="$$(gofmt -l cmd internal sdk skills)" || exit 1; \
	if [ -n "$$files" ]; then printf 'Run make fmt to format:\n%s\n' "$$files"; exit 1; fi
	go vet ./...

race:
	go test -race ./...

check: lint test race

dist:
	python3 scripts/dist.py

help:
	@printf '%s\n' \
	  'build     Build bin/gws (default)' \
	  'install   Install the current checkout with go install' \
	  'fmt       Format Go files in place' \
	  'lint      Check formatting and run go vet' \
	  'unit      Run Go unit tests' \
	  'e2e       Build and test the CLI in temporary repositories' \
	  'test      Run unit and end-to-end tests' \
	  'race      Run Go tests with the race detector' \
	  'check     Run lint, test and race' \
	  'dist      Package release archives (set VERSION=vX.Y.Z)'
