GO ?= go
STATICCHECK_VERSION := v0.8.2
GOVULNCHECK_VERSION := v1.10.0
MIN_COVERAGE := 80

.PHONY: check format lint test vuln build build-mcp build-grpc smoke mcp-smoke grpc-smoke preview-smoke runtime-test

check: format lint test vuln smoke mcp-smoke grpc-smoke preview-smoke

format:
	@files=$$(gofmt -l cmd internal integration); test -z "$$files" || { printf 'Run gofmt on these files:\n%s\n' "$$files"; exit 1; }

lint:
	$(GO) mod verify
	$(GO) vet -tags=integration ./...
	$(GO) run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) -tags=integration ./...

test:
	$(GO) test -race -covermode=atomic -coverprofile=coverage.out ./...
	@awk 'NR > 1 && $$1 !~ /[.]pb[.]go:/ { total += $$2; if ($$3) covered += $$2 } END { if (!total) exit 1; pct = covered * 100 / total; printf "Total statement coverage (excluding generated Protobuf): %.1f%%\n", pct; exit (pct < $(MIN_COVERAGE)) }' coverage.out

vuln:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) -tags=integration -test ./...

build:
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/rdt ./cmd/rdt

build-mcp:
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/rdt-mcp ./cmd/rdt-mcp

build-grpc:
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/rdt-grpc ./cmd/rdt-grpc

smoke: build
	sh scripts/smoke.sh "$(CURDIR)/bin/rdt" "$(CURDIR)/examples/presets"

mcp-smoke: build-mcp
	@deps=$$($(GO) list -deps ./cmd/rdt) && ! printf '%s\n' "$$deps" | grep '^github.com/modelcontextprotocol/go-sdk/'
	RDT_MCP_TEST_BIN="$(CURDIR)/bin/rdt-mcp" $(GO) test -count=1 -run ^TestMCPTools$$ -v ./cmd/rdt-mcp

grpc-smoke: build-grpc
	RDT_GRPC_TEST_BIN="$(CURDIR)/bin/rdt-grpc" $(GO) test -count=1 -run ^TestGRPC$$ -v ./cmd/rdt-grpc

preview-smoke: build build-mcp build-grpc
	RDT_PREVIEW_TEST_BIN_DIR="$(CURDIR)/bin" $(GO) test -count=1 -run '^TestPreviewContract' -v ./cmd/rdt-grpc

runtime-test: build
	$(GO) test -tags=integration -count=1 -timeout=22m -v ./integration
