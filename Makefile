# KAE — common development tasks
#
# Why this exists: CI fails on `gofmt -l` and there was no local way to
# catch that before pushing. Run `make fmt` before committing, or install
# the pre-commit hook once with `make hooks`.

.PHONY: help fmt fmt-check test build vet hooks ci

help:
	@echo "make fmt        format all Go modules in place"
	@echo "make fmt-check  fail if anything is unformatted (same check as CI)"
	@echo "make test       run all tests in all modules"
	@echo "make build      build all modules"
	@echo "make vet        vet all modules"
	@echo "make hooks      install the pre-commit gofmt hook"
	@echo "make ci         fmt-check + vet + build + test (what CI runs)"

# Modules with their own go.mod. Keep in sync with .github/workflows/ci.yml.
MODULES := . kae-lens mcp kae-analyzer

fmt:
	@for m in $(MODULES); do \
		if [ -f $$m/go.mod ]; then \
			echo "gofmt: $$m"; \
			(cd $$m && gofmt -w .); \
		fi; \
	done

fmt-check:
	@fail=0; \
	for m in $(MODULES); do \
		if [ -f $$m/go.mod ]; then \
			out=$$(cd $$m && gofmt -l .); \
			if [ -n "$$out" ]; then echo "UNFORMATTED in $$m:"; echo "$$out"; fail=1; fi; \
		fi; \
	done; \
	if [ $$fail -ne 0 ]; then echo "run 'make fmt' to fix"; exit 1; fi; \
	echo "all modules formatted"

vet:
	@for m in $(MODULES); do if [ -f $$m/go.mod ]; then (cd $$m && go vet ./...); fi; done

build:
	@for m in $(MODULES); do if [ -f $$m/go.mod ]; then (cd $$m && go build ./...); fi; done

test:
	@for m in $(MODULES); do if [ -f $$m/go.mod ]; then echo "test: $$m"; (cd $$m && go test ./...) || exit 1; fi; done

ci: fmt-check vet build test

hooks:
	@git config core.hooksPath .githooks
	@echo "pre-commit hook installed (.githooks/pre-commit)"
	@echo "it runs 'make fmt-check' and refuses the commit if anything is unformatted"
