.PHONY: install frontend-lock dev dev-runtime dev-backend dev-frontend check test build binary clean init-local compose-config compose-up compose-down deploy backup health verify-backup restore-backup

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
	@test -S "$${MICROFLOWER_RUN_DIR:-/run/microflower}/microflower.sock" || (echo 'start Microflower first and set MICROFLOWER_RUN_DIR if its socket is not under /run/microflower' >&2; exit 1)
	@docker network inspect microgarden-proxy >/dev/null 2>&1 || docker network create microgarden-proxy >/dev/null
	APP_IMAGE=microgarden:dev docker compose -f compose.yaml -f compose.dev.yaml up -d --build app
	cd frontend && VITE_BACKEND_TARGET=http://127.0.0.1:8080 npm run dev

dev-backend:
	cd backend && $(MAKE) run

dev-frontend:
	cd frontend && npm run dev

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
	APP_IMAGE="$${APP_IMAGE:-microgarden:dev}" docker compose config --quiet

compose-up:
	@docker network inspect microgarden-proxy >/dev/null 2>&1 || docker network create microgarden-proxy >/dev/null
	APP_IMAGE="$${APP_IMAGE:-microgarden:dev}" docker compose -f compose.yaml -f compose.dev.yaml up -d --build app

compose-down:
	APP_IMAGE="$${APP_IMAGE:-microgarden:dev}" docker compose down

deploy:
	sudo ./deploy.sh

backup:
	sudo ./ops/backup.sh

health:
	./ops/check-production.sh

verify-backup:
	@test -n "$(PATH)" || (echo 'usage: make verify-backup PATH=/srv/microgarden/control/backups/microgarden-...' >&2; exit 2)
	docker exec microgarden microgarden verify-backup "$(PATH)"

restore-backup:
	@test -n "$(PATH)" || (echo 'usage: make restore-backup PATH=/srv/microgarden/control/backups/microgarden-...' >&2; exit 2)
	docker stop microgarden
	docker run --rm --volumes-from microgarden --entrypoint microgarden "$${APP_IMAGE}" restore-backup "$(PATH)"
	docker start microgarden
