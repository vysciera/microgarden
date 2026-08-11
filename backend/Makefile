.PHONY: run test build clean

run:
	@set -a; if [ -f .env ]; then . ./.env; fi; set +a; go run ./cmd/server

test:
	CGO_ENABLED=1 go test ./...

build:
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -o bin/microgarden ./cmd/server

clean:
	rm -rf bin
