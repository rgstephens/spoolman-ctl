APP     := spoolctl
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo "0.1.0-dev")
DATE    := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X github.com/rgstephens/spoolman-ctl/cmd.Version=$(VERSION) \
	-X github.com/rgstephens/spoolman-ctl/cmd.BuildDate=$(DATE)

.PHONY: build run test test-live tidy clean snapshot release

## Build the binary for this platform into bin/
build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(APP) .

## Run without building (ARGS="import order.txt --dry-run")
run:
	go run -ldflags "$(LDFLAGS)" . $(ARGS)

## Unit tests (no network)
test:
	go vet ./...
	go test ./...

## Extraction tests against the Claude API (costs a fraction of a cent)
test-live:
	SPOOLCTL_LIVE=1 go test ./internal/extract/ -run Live -v

tidy:
	go mod tidy

clean:
	rm -rf bin/ dist/

## Local GoReleaser build of every platform, nothing published
snapshot:
	goreleaser release --snapshot --clean

## Tag and push; GitHub Actions publishes the release and the tap formula (TAG=v0.1.0)
release:
	@if [ -z "$(TAG)" ]; then echo "Usage: make release TAG=v0.1.0"; exit 1; fi
	git tag $(TAG)
	git push origin $(TAG)
