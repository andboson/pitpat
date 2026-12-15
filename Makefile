VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.DEFAULT_GOAL := help
.PHONY: help all tidy fmt lint test build run audit clean

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-8s %s\n", $$1, $$2}'

all: tidy fmt lint test build ## Everything CI checks, plus a build

tidy: ## Sync go.mod and go.sum
	go mod tidy

fmt: ## Format code (gofumpt + goimports, per .golangci.yaml)
	golangci-lint fmt

lint: ## Lint (golangci-lint, config in .golangci.yaml)
	golangci-lint run ./...

test: ## Run tests with the race detector and print coverage
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

build: ## Build bin/pitpat for this OS
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/pitpat ./cmd/pitpat

run: ## Run without opening a browser
	go run ./cmd/pitpat -no-browser

audit: ## Verify modules and check for known vulnerabilities
	go mod verify
	go vet ./...
	go tool govulncheck ./...

clean: ## Remove build output
	rm -rf bin coverage.out
