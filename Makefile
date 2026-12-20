.PHONY: dev-api web-dev test build sqlc

dev-api:
	WEB_DEV=1 go run ./cmd/palla serve

web-dev:
	cd web && npm run dev

test:
	go test ./...
	cd web && npm test -- --run

build:
	cd web && npm ci && npm run build
	CGO_ENABLED=0 go build -o bin/palla ./cmd/palla

sqlc:
	sqlc generate
