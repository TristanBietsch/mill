# copied from rex f792f1b, trimmed for mill M0
.PHONY: test test-race cover vet vet-windows test-windows lint vuln layering errors-check check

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

# cover runs every test once with the race detector and a merged profile
# (-coverpkg=./..., so a package is credited for statements any test runs), then
# checks the profile against the per-layer floors and coverage.txt (D39, F13).
# The profile is a mktemp file removed on every exit path; the first failing
# status wins.
cover:
	@out=$$(mktemp) || exit 1; \
	trap 'rm -f "$$out"' EXIT INT TERM; \
	go test -race -covermode=atomic -coverpkg=./... -coverprofile=$$out ./...; s1=$$?; \
	MILL_COVERPROFILE=$$out go test ./internal/archtest/ -run TestCoverageFloors -count=1; s2=$$?; \
	if [ $$s1 -ne 0 ]; then exit $$s1; fi; exit $$s2

vet:
	go vet ./...

# vet-windows compiles the module and its tests for Windows (headless D3).
vet-windows:
	GOOS=windows go vet ./...

# test-windows runs the unit tests of internal/proc and of every package that
# does not depend on it (non-test deps): no process runs on Windows in 1.0
# (ADR-030), and proc's Windows tests check its stub refuses to start one.
test-windows:
	@mod=$$(go list -m); \
	pkgs=$$(go list -f '{{.ImportPath}} {{join .Deps " "}}' ./... | awk -v p="$$mod/internal/proc" '{ ok = 1; for (i = 2; i <= NF; i++) if ($$i == p) ok = 0; if (ok) print $$1 }'); \
	go test $$pkgs

lint:
	$(GOLANGCI_LINT) run ./...

vuln:
	$(GOVULNCHECK) ./...

# layering runs the layer checker alone (internal/archtest, layers.md §8.1).
# It also runs inside test and test-race.
layering:
	go test ./internal/archtest/

# errors-check keeps error codes honest (spec §29.11, errors.md §2): every
# code is registered, used, documented, has goldens and is created in an
# allowed layer. It also runs inside test and test-race.
errors-check:
	go test ./internal/errs/errscheck/

# check is the gate: vet (also for Windows), race-enabled tests with coverage
# floors, lint, known vulns, layering, error codes.
check: vet vet-windows cover lint vuln layering errors-check
