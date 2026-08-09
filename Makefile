.PHONY: install frontend-lock dev dev-runtime dev-backend dev-frontend dev-agent check test build binary clean init-local compose-config compose-up compose-down deploy backup health verify-backup restore-backup

install:
	cd frontend && if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi

frontend-lock:
	docker run --rm \
		--user "$$(id -u):$$(id -g)" \
		-e HOME=/tmp \
		-v "$(CURDIR)/frontend:/src/frontend" \
		-w /src/frontend \
		node:24.16.0-alpine3.24 \
		npm install --package-lock-only --ignore-scripts --no-audit --no-fund

dev:
	@set -e; \
	(cd backend && $(MAKE) run) & backend_pid=$$!; \
	trap 'kill $$backend_pid 2>/dev/null || true' EXIT INT TERM; \
	cd frontend && npm run dev

dev-runtime:
	docker compose -f compose.yaml -f compose.dev.yaml up -d --build
	cd frontend && VITE_BACKEND_TARGET=http://127.0.0.1:8080 npm run dev

dev-backend:
	cd backend && $(MAKE) run

dev-frontend:
	cd frontend && npm run dev

dev-agent:
	cd backend && $(MAKE) run-agent

check:
	cd frontend && npm run check

test:
	cd backend && $(MAKE) test
	cd frontend && npm run check

build:
	cd frontend && if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi
	cd frontend && npm run check && npm run build
	rm -rf backend/cmd/server/webdist
	mkdir -p backend/cmd/server/webdist
	cp -R frontend/dist/. backend/cmd/server/webdist/
	cd backend && $(MAKE) build

binary: build

clean:
	cd backend && $(MAKE) clean
	rm -rf frontend/dist frontend/node_modules

init-local:
	./ops/init-local.sh

compose-config:
	docker compose config --quiet

compose-up:
	docker compose -f compose.yaml -f compose.dev.yaml up -d --build

compose-down:
	docker compose down

deploy:
	./deploy.sh

backup:
	./ops/backup.sh

health:
	./ops/check-production.sh

verify-backup:
	@test -n "$(PATH)" || (echo 'usage: make verify-backup PATH=/app/data/backups/microgarden-...' >&2; exit 2)
	docker compose exec -T app microgarden verify-backup "$(PATH)"

restore-backup:
	@test -n "$(PATH)" || (echo 'usage: make restore-backup PATH=/app/data/backups/microgarden-...' >&2; exit 2)
	docker compose stop app
	docker compose run --rm --no-deps app restore-backup "$(PATH)"
	docker compose start app
