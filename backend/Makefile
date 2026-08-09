.PHONY: run run-agent test build clean

run:
	@set -a; if [ -f .env ]; then . ./.env; fi; set +a; go run ./cmd/server

run-agent:
	@set -a; if [ -f .env ]; then . ./.env; fi; set +a; go run ./cmd/agent

test:
	@test -z "$$(gofmt -l cmd internal)" || (echo 'Run gofmt on:'; gofmt -l cmd internal; exit 1)
	CGO_ENABLED=1 go test ./...
	CGO_ENABLED=1 go vet ./...

build:
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o bin/microgarden ./cmd/server
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/microgarden-agent ./cmd/agent
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/microgarden-static ./cmd/staticserver
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/microgarden-probe ./cmd/probe

clean:
	rm -rf bin
