GO ?= go
STATICCHECK_VERSION := v0.8.2
GOVULNCHECK_VERSION := v1.10.0
MIN_COVERAGE := 80

.PHONY: check format lint test vuln build smoke runtime-test

check: format lint test vuln smoke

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

smoke: build
	sh scripts/smoke.sh "$(CURDIR)/bin/rdt" "$(CURDIR)/examples/presets"

runtime-test: build
	$(GO) test -tags=integration -count=1 -v ./integration
