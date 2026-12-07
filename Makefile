GO ?= go
STATICCHECK_VERSION := v0.8.2
GOVULNCHECK_VERSION := v1.10.0
MIN_COVERAGE := 80

.PHONY: check format lint test vuln build build-mcp build-rpc smoke mcp-smoke rpc-smoke runtime-test

check: format lint test vuln smoke mcp-smoke rpc-smoke

format:
	@files=$$(gofmt -l cmd internal integration); test -z "$$files" || { printf 'Run gofmt on these files:\n%s\n' "$$files"; exit 1; }

lint:
	$(GO) mod verify
	$(GO) vet -tags=integration ./...
	$(GO) run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) -tags=integration ./...

test:
	$(GO) test -race -covermode=atomic -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | awk '/^total:/ { sub(/%$$/, "", $$3); print "Total statement coverage:", $$3 "%"; passed = ($$3 + 0 >= $(MIN_COVERAGE)) } END { exit !passed }'

vuln:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) -tags=integration -test ./...

build:
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/rdt ./cmd/rdt

build-mcp:
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/rdt-mcp ./cmd/rdt-mcp

build-rpc:
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/rdt-rpc ./cmd/rdt-rpc

smoke: build
	sh scripts/smoke.sh "$(CURDIR)/bin/rdt" "$(CURDIR)/examples/presets"

mcp-smoke: build-mcp
	@deps=$$($(GO) list -deps ./cmd/rdt) && ! printf '%s\n' "$$deps" | grep '^github.com/modelcontextprotocol/go-sdk/'
	RDT_MCP_TEST_BIN="$(CURDIR)/bin/rdt-mcp" $(GO) test -count=1 -run ^TestMCPTools$$ -v ./cmd/rdt-mcp

rpc-smoke: build-rpc
	RDT_RPC_TEST_BIN="$(CURDIR)/bin/rdt-rpc" $(GO) test -count=1 -run ^TestRPC$$ -v ./cmd/rdt-rpc

runtime-test: build
	$(GO) test -tags=integration -count=1 -v ./integration
