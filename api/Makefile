# MPT-API – lokale Entwicklung
#   make dev       Postgres starten + API starten (Migrationen laufen beim Start)
#   make test      Tests
#   make help      alle Ziele

SHELL := /bin/bash
-include .env
export

# Die globale Go-Proxy-Einstellung dieses Rechners zeigt auf einen nicht erreichbaren Firmen-Proxy.
GOPROXY ?= https://proxy.golang.org,direct
export GOPROXY

SQLC_IMAGE := sqlc/sqlc:1.29.0
VERSION    := $(shell git describe --always --dirty 2>/dev/null || echo dev)

.PHONY: help dev run seed db-up db-down db-reset db-psql migrate-up migrate-down migrate-status sqlc gen gen-go gen-ts spec-check test vet build env

help:
	@grep -E '^[a-z-]+:.*?## ' $(MAKEFILE_LIST) | awk -F':.*?## ' '{printf "  %-16s %s\n", $$1, $$2}'

env: ## .env aus .env.example anlegen (falls nicht vorhanden)
	@test -f .env || (cp .env.example .env && echo ".env angelegt")

dev: env db-up run ## Postgres + API starten

run: ## API starten
	go run -ldflags "-X main.version=$(VERSION)" ./cmd/api

db-up: ## Postgres (Docker) starten und warten, bis es bereit ist
	docker compose up -d --wait db

db-down: ## Postgres stoppen (Daten bleiben)
	docker compose down

db-reset: ## Postgres inkl. Daten löschen und neu starten
	docker compose down -v
	docker compose up -d --wait db

db-psql: ## psql-Konsole
	docker compose exec db psql -U mpt -d mpt

seed: ## Demo-Daten aus web/data importieren (löscht vorhandene Daten)
	go run ./cmd/api seed -reset

migrate-up: ## Migrationen anwenden
	go run ./cmd/api migrate up

migrate-down: ## letzte Migration zurückrollen
	go run ./cmd/api migrate down

migrate-status: ## Migrationsstatus
	go run ./cmd/api migrate status

sqlc: ## Go-Code aus db/queries erzeugen (sqlc per Docker)
	docker run --rm -v "$(CURDIR)":/src -w /src $(SQLC_IMAGE) generate

gen: spec-check gen-go gen-ts ## openapi.yaml prüfen, Go- und TS-Code erzeugen

spec-check: ## openapi.yaml validieren (kin-openapi)
	go test -run TestOpenAPISpec .

gen-go: ## Go-Server-Code aus openapi.yaml (internal/apigen)
	go tool oapi-codegen -config oapi-codegen.yaml openapi.yaml

gen-ts: ## TS-Typen aus openapi.yaml (web/types/api.gen.ts)
	npm --prefix ../web run gen:api

vet: ## go vet + gofmt-Prüfung
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "gofmt: Dateien oben formatieren" && exit 1)
	go vet ./...

test: ## Tests
	go test ./...

build: ## Binary nach bin/api
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/api ./cmd/api
