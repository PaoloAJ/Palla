.PHONY: dev-api web-dev test build sqlc deploy test-scripts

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

# make deploy HOST=server [ARCH=amd64|arm64]
HOST ?=
ARCH ?= amd64

deploy:
	scripts/deploy.sh "$(HOST)" $(ARCH)

test-scripts:
	bash scripts/scripts_test.sh
