BINARY  := kubectl-deck
MODULE  := github.com/kubemoot/kubectl-deck
VERSION ?= 0.0.0
# The date of the commit, never the clock, so two builds of one commit are byte-identical.
DATE    := $(shell git log -1 --format=%cI)
COMMIT  := $(shell git rev-parse --short HEAD)
LDFLAGS := -s -w -X $(MODULE)/internal/version.Version=$(VERSION) -X $(MODULE)/internal/version.Commit=$(COMMIT) \
	-X $(MODULE)/internal/version.Date=$(DATE)

LOCALBIN := $(shell pwd)/bin
GOLANGCI_LINT := $(LOCALBIN)/golangci-lint
# renovate: datasource=github-releases depName=golangci/golangci-lint
GOLANGCI_LINT_VERSION ?= v2.14.0
# renovate: datasource=go depName=golang.org/x/vuln
GOVULNCHECK_VERSION ?= v1.11.0

.PHONY: build
build: ## Build the kubectl-deck binary
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/kubectl-deck

.PHONY: build-all
build-all: ## Compile every package (nothing is written)
	CGO_ENABLED=0 go build -ldflags="-s -w" ./...

.PHONY: test
test: ## Run the short tier with coverage
	go test -short -coverprofile=cover.out ./...

.PHONY: test-race
test-race: ## Run the short tier with the race detector (requires CGO)
	CGO_ENABLED=1 go test -short -race -count=1 ./...

.PHONY: test-race-concurrent
test-race-concurrent: ## The packages with concurrency, 20 times over, with the race detector
	CGO_ENABLED=1 go test -short -race -count=20 ./internal/forward/... ./internal/lock/... ./internal/clipboard/... ./internal/session/... ./internal/loginproxy/...

.PHONY: test-browser
test-browser: ## The settings page in a real Chrome (set DECK_CHROME to the Chrome binary when the first one found cannot read /tmp)
	DECK_BROWSER_TEST=1 go test -tags medium -count=1 -run 'Browser|Axe' ./internal/settings

.PHONY: test-browser-webkit
test-browser-webkit: ## The same tests in WebKit, Safari's engine (needs Node; downloads Playwright's WebKit)
	cd internal/settings/testdata/webkit && npm ci && npx playwright install webkit
	DECK_BROWSER_TEST=1 DECK_BROWSER_ENGINE=webkit go test -tags medium -count=1 -run 'Browser|Axe' ./internal/settings

.PHONY: test-medium
test-medium: ## Medium tier: a fake API server and real local sockets
	go test -run Medium -tags=medium ./...

.PHONY: test-long
test-long: ## Long tier: a throwaway kind cluster with its own KUBECONFIG (needs kind and docker)
	scripts/e2e-kind.sh

.PHONY: lint
lint: golangci-lint ## Run golangci-lint (CC<=10, cognitive 15, dupl, forbidigo, depguard)
	$(GOLANGCI_LINT) run

.PHONY: fmt
fmt: ## Format the code
	gofmt -w .

.PHONY: docs-schema
docs-schema: ## Copy the embedded JSON Schema to docs/ (a test checks they match)
	cp internal/config/schema/settings.schema.json docs/settings.schema.json

HELM ?= helm
REPORT ?= catalog-drift.md

.PHONY: catalog-drift
catalog-drift: ## Render each catalog row's chart or manifest at its latest version and report rows that drifted (needs helm and network)
	go run ./hack/catalog-drift -helm "$(HELM)" -report "$(REPORT)"

.PHONY: architecture
architecture: ## The ADL rules and their fitness functions
	bash architecture/verify/run-all.sh

# verify runs its steps in order; test writes cover.out, so they must not run in parallel.
.NOTPARALLEL:

.PHONY: verify
verify: tidy-check build-all test lint ## What CI's short gate runs: tidy check, build, unit tests with coverage, lint

.PHONY: vuln
vuln: ## Known vulnerabilities reachable from the code (govulncheck, pinned; needs network)
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

.PHONY: demo
demo: ## Rebuild docs/assets/deck-demo.gif (a dev tool: kind, helm, vhs, ffmpeg, Playwright; never run in CI)
	hack/demo/make-demo.sh

.PHONY: demo-media
demo-media: ## Rebuild the shorter animations and the screenshots of the docs (the same tools as demo)
	hack/demo/make-demo.sh --media

.PHONY: tidy-check
tidy-check: ## Fail when go.mod or go.sum is not tidy
	go mod tidy -diff

.PHONY: tidy
tidy: ## Tidy go.mod / go.sum
	go mod tidy

.PHONY: hooks
hooks: ## Install the git pre-commit gate (gofmt + lint)
	git config core.hooksPath .githooks

.PHONY: golangci-lint
golangci-lint: $(LOCALBIN) ## Install golangci-lint into ./bin if missing
	@test -x $(GOLANGCI_LINT) || GOBIN=$(LOCALBIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(LOCALBIN):
	mkdir -p $(LOCALBIN)

# The documentation site: Hugo + Docsy in site/, built from docs/. The pinned Hugo (site/.hugo-version) is
# installed into site/.tools/bin by site/scripts/install-hugo.sh and found first on PATH.
SITE_URL ?= https://kubemoot.github.io/kubectl-deck/
SITE_PATH := $(CURDIR)/site/.tools/bin:$(CURDIR)/site/scripts/bin:$$PATH

.PHONY: site
site: ## Build the documentation site into site/public and check it (needs the pinned Hugo and Node, see site/.nvmrc)
	PATH="$(SITE_PATH)" site/scripts/check-hugo-version.sh
	cd site && npm ci
	cd site && PATH="$(SITE_PATH)" hugo --gc --minify --baseURL "$(SITE_URL)"
	site/scripts/check-site.sh site/public

.PHONY: site-test
site-test: ## Test the site's scripts (the Hugo installer and the site check) against fixtures
	site/scripts/install-hugo.test.sh
	site/scripts/check-site.test.sh

.PHONY: site-serve
site-serve: ## Preview the site on http://127.0.0.1:1313/kubectl-deck/ (Ctrl+C stops it)
	cd site && npm ci && PATH="$(SITE_PATH)" hugo server --bind 127.0.0.1 --port 1313 --baseURL http://127.0.0.1:1313/kubectl-deck/

.PHONY: help
help: ## List targets
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-22s %s\n", $$1, $$2}'
