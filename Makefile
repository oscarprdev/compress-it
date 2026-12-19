.PHONY: install dev backend frontend build start

install:
	cd frontend && npm install

# Go API on :8080 and Astro dev server on :4321 (proxies /api to Go).
dev:
	$(MAKE) -j2 backend frontend

backend:
	cd backend && go run ./cmd/server

frontend:
	cd frontend && npm run dev

# Single binary that serves the built page and the API on :8080.
build:
	cd frontend && npm run build
	cd backend && go build -o bin/compress-it ./cmd/server

start: build
	cd backend && ./bin/compress-it
