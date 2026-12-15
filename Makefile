# OpenHex developer shortcuts. Everything here also works by hand; see CONTRIBUTING.md.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PORT    ?= 8099
IMAGE   ?= openhex:local

.PHONY: all build test vet fmt demo smoke docker clean

all: build

build: ## Build the single static binary ./openhex
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o openhex ./cmd/openhex

test: ## gofmt check, go vet and the Go tests
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "Run gofmt on:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

demo: ## Run against the built-in stand-in TrueNAS (truenas_admin / demo)
	go run ./cmd/openhex --demo

smoke: build ## Render every page in jsdom, then run each flow test on a fresh demo server
	cd web-tests && npm install --no-audit --no-fund
	@set -e; \
	./openhex --demo --listen 127.0.0.1:$(PORT) & pid=$$!; \
	trap 'kill $$pid 2>/dev/null || true' EXIT; \
	for i in $$(seq 1 50); do curl -fsS http://127.0.0.1:$(PORT)/api/meta >/dev/null 2>&1 && break; sleep 0.2; done; \
	node web-tests/smoke.mjs http://127.0.0.1:$(PORT); \
	kill $$pid; \
	port=$$(( $(PORT) + 1 )); \
	for t in web-tests/*.mjs; do \
	  [ "$$(basename $$t)" = smoke.mjs ] && continue; \
	  port=$$((port + 1)); \
	  ./openhex --demo --listen 127.0.0.1:$$port & pid=$$!; \
	  for i in $$(seq 1 50); do curl -fsS http://127.0.0.1:$$port/api/meta >/dev/null 2>&1 && break; sleep 0.2; done; \
	  echo "== $$t"; node $$t http://127.0.0.1:$$port; \
	  kill $$pid; \
	done

docker: ## Build the container image
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .

clean:
	rm -f openhex
