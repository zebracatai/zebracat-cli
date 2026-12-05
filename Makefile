BINARY  := zebracat
PKG     := github.com/zebracatai/zebracat-cli
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
  -X $(PKG)/internal/version.Version=$(VERSION) \
  -X $(PKG)/internal/version.Commit=$(COMMIT) \
  -X $(PKG)/internal/version.Date=$(DATE)

API     ?= https://api.zebracat.ai

.PHONY: build install test vet fmt lint clean tidy generate openapi capabilities readme-commands

build: ## Build the binary into ./bin
	@mkdir -p bin
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) .

install: ## Install into $GOBIN
	go install -ldflags "$(LDFLAGS)" .

test: ## Run tests
	go test ./...

vet: ## go vet
	go vet ./...

fmt: ## gofmt
	gofmt -w .

generate: ## Regenerate internal/client/enums_gen.go from the schema copy
	go generate ./...

openapi: ## Refresh the schema copy from $(API)/docs/openapi.json, then regenerate
	curl -fsS $(API)/docs/openapi.json -o internal/openapi/openapi.json.new
	go run ./internal/openapi/enumgen -validate internal/openapi/openapi.json.new
	mv internal/openapi/openapi.json.new internal/openapi/openapi.json
	go generate ./...

capabilities: ## Refresh the capability table copy from $(API)/api/v1/public/capabilities
	curl -fsS $(API)/api/v1/public/capabilities -o internal/openapi/capabilities.json.new
	python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d["capabilities"]; open(sys.argv[2],"w").write(json.dumps(d,indent=2,ensure_ascii=False)+"\n")' internal/openapi/capabilities.json.new internal/openapi/capabilities.json
	rm internal/openapi/capabilities.json.new

readme-commands: ## Rewrite README.md's Commands block from the binary's command list
	ZEBRACAT_UPDATE_README=1 go test ./cmd -run TestReadmeCommandsBlock -count=1

lint: ## golangci-lint (if installed)
	golangci-lint run ./... || echo "golangci-lint not installed; skipping"

tidy: ## Tidy modules
	go mod tidy

clean:
	rm -rf bin dist
