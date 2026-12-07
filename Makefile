# copied from rex f792f1b, trimmed for mill M0
.PHONY: test test-race vet lint vuln layering check

# Lint tools run via `go run` at pinned versions so they're built with the
# repo's Go toolchain (a golangci-lint built with an older Go can't read this
# toolchain's export data).
GOLANGCI_LINT_PKG := github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0
GOLANGCI_LINT ?= go run $(GOLANGCI_LINT_PKG)
GOVULNCHECK ?= go run golang.org/x/vuln/cmd/govulncheck@v1.8.0

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

lint:
	$(GOLANGCI_LINT) run ./...

vuln:
	$(GOVULNCHECK) ./...

# layering runs the layer checker alone (internal/archtest, layers.md §8.1).
# It also runs inside test and test-race.
layering:
	go test ./internal/archtest/

# check is the gate: vet, race-enabled tests, lint, known vulns, layering.
check: vet test-race lint vuln layering
