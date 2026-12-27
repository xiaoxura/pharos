VERSION       ?= 0.1.16
AGENT_VERSION ?= 0.1.9
COMMIT        ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS       := -s -w -X github.com/xiaoxura/pharos/internal/version.Version=$(VERSION) -X github.com/xiaoxura/pharos/internal/version.AgentVersion=$(AGENT_VERSION) -X github.com/xiaoxura/pharos/internal/version.Commit=$(COMMIT)
AGENT_LDFLAGS := -s -w -X github.com/xiaoxura/pharos/internal/version.AgentVersion=$(AGENT_VERSION)

.PHONY: web build build-server build-agent build-agents release test clean

web:
	cd web && pnpm install --frozen-lockfile || pnpm install
	cd web && pnpm build

build-server: web
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/pharos ./cmd/pharos

build-agent:
	CGO_ENABLED=0 go build -ldflags "$(AGENT_LDFLAGS)" -o bin/pharos-agent ./cmd/pharos-agent

build: build-server build-agent

build-agents:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "$(AGENT_LDFLAGS)" -o bin/pharos-agent-linux-amd64 ./cmd/pharos-agent
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags "$(AGENT_LDFLAGS)" -o bin/pharos-agent-linux-arm64 ./cmd/pharos-agent
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags "$(AGENT_LDFLAGS)" -o bin/pharos-agent-darwin-amd64 ./cmd/pharos-agent
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags "$(AGENT_LDFLAGS)" -o bin/pharos-agent-darwin-arm64 ./cmd/pharos-agent
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(AGENT_LDFLAGS)" -o bin/pharos-agent-windows-amd64.exe ./cmd/pharos-agent

release: web build-agents
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/pharos-linux-amd64 ./cmd/pharos
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o bin/pharos-linux-arm64 ./cmd/pharos

test:
	go test -v ./...

clean:
	rm -rf bin/ web/dist/*
	touch web/dist/.gitkeep
