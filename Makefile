SHELL := /bin/sh

BIN := bin/shortlink
VERSION ?= dev
TEMPL := $(shell go env GOPATH)/bin/templ
TEST_DATABASE_URL ?= postgres://shortlink:shortlink@localhost:5433/shortlink?sslmode=disable

.PHONY: help generate build run dev test test-race test-integration vet fmt tidy hashpw docker-up docker-down docker-clean

help:
	@echo "Targets:"
	@echo "  generate          Generate templ Go files"
	@echo "  build             Generate and build bin/shortlink"
	@echo "  run               Generate and run the server"
	@echo "  test              Run unit tests"
	@echo "  test-race         Run unit tests with the race detector"
	@echo "  test-integration  Run PostgreSQL store tests (needs TEST_DATABASE_URL)"
	@echo "  vet               Run go vet"
	@echo "  hashpw            Print a bcrypt hash for ADMIN_PASSWORD_HASH"
	@echo "  docker-up         Start PostgreSQL + app with Compose"
	@echo "  docker-down       Stop Compose services"
	@echo "  docker-clean      Stop Compose services and delete the database volume"

generate:
	$(TEMPL) generate ./...

build: generate
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o $(BIN) ./cmd/server

run: generate
	@if [ -f .env ]; then set -a; . ./.env; set +a; fi; go run ./cmd/server

dev: run

test: generate
	go test ./...

test-race: generate
	go test -race ./...

test-integration:
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./internal/store/postgres -run Integration -v

vet: generate
	go vet ./...

fmt:
	$(TEMPL) fmt ./...
	gofmt -w cmd internal web

tidy:
	go mod tidy

hashpw:
	go run ./cmd/hashpw

docker-up:
	docker compose up --build

docker-down:
	docker compose down

docker-clean:
	docker compose down -v
