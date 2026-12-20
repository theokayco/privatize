# Privatize CLI. Standard library only: `go build` is all it needs.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG     := github.com/theokayco/privatize/cli/internal/cli
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)
LISTS   ?= ../lists

.PHONY: all build test vet data hosts golden sample cross clean

all: vet test build

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/privatize ./cmd/privatize

test:
	go test ./...

vet:
	go vet ./...
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "run gofmt -w ." && exit 1)

# Copy the snapshot and SDK map from the lists build into internal/data (embedded in the binary).
# Same as: go generate ./internal/data
data:
	cd internal/data && go run ../../tools/copydata -from ../../$(LISTS)/dist -to .

# Regenerate internal/config/hosts.go from platform.json (the one place for host names).
hosts:
	go generate ./internal/config

# Regenerate the lookup parity answers with lists/lib/lookup.mjs (needs Node).
golden:
	node tools/golden/golden.mjs $(LISTS)

# The made-up household log used in the README and tests, and its report.
sample: build
	go run ./tools/samplelog
	./bin/privatize report testdata/samples/pihole.log --html testdata/samples/report.html

# Prove cross-compiling works (release builds come from .goreleaser.yaml).
cross:
	GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/privatize-darwin-arm64 ./cmd/privatize
	GOOS=darwin  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/privatize-darwin-amd64 ./cmd/privatize
	GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/privatize-linux-amd64 ./cmd/privatize
	GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/privatize-linux-arm64 ./cmd/privatize
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/privatize-windows-amd64.exe ./cmd/privatize
	GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/privatize-windows-arm64.exe ./cmd/privatize

clean:
	go clean
	rm -rf ./bin ./dist
