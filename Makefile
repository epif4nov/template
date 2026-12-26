SHELL := /bin/bash
export PATH := $(HOME)/.local/bin:$(PATH)
VERSION ?= $(shell git describe --always --dirty)
GO_LDFLAGS := -X main.version=$(VERSION)

.PHONY: migrate migrate-down migrate-status run generate test test-integration lint build

migrate:
	@set -a; source .env; set +a; \
	go tool goose -dir migrations postgres "$$DATABASE_URL" up

migrate-down:
	@set -a; source .env; set +a; \
	go tool goose -dir migrations postgres "$$DATABASE_URL" down

migrate-status:
	@set -a; source .env; set +a; \
	go tool goose -dir migrations postgres "$$DATABASE_URL" status

run:
	@set -a; source .env.example; source .env; set +a; \
	go run -ldflags "$(GO_LDFLAGS)" ./cmd/trip-service

generate:
	go generate -x ./internal/usecase/trip/... ./internal/http/trip/... ./internal/infra/telemetry/...
	go tool oapi-codegen \
		-generate types,chi-server \
		-package api \
		-o internal/generated/api.gen.go \
		contracts/openapi/trip-service.openapi.yaml

test:
	CGO_ENABLED=1 go test -race -count=2 ./...
	go test -cover ./internal/domain/... ./internal/usecase/...

test-integration:
	@set -e; set -a; if [[ -f .env ]]; then source .env; fi; set +a; \
	CGO_ENABLED=1 go test -race -count=2 -tags=integration ./internal/repository/trip/... ./internal/infra/kafka/...

lint:
	golangci-lint run ./...

build:
	go build -ldflags "$(GO_LDFLAGS)" ./...

.PHONY: generate-proto

generate: generate-proto

generate-proto:
	@set -e; \
	bin=$$(mktemp -d); \
	trap 'rm -rf "$$bin"' EXIT; \
	GOBIN="$$bin" go install google.golang.org/protobuf/cmd/protoc-gen-go; \
	GOBIN="$$bin" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc; \
	PATH="$$bin:$$PATH" protoc \
		-I contracts/proto \
		--go_out=internal/generated \
		--go_opt=paths=source_relative \
		--go_opt=Mtrip/v1/trip_service.proto=github.com/epif4nov/template/internal/generated/trip/v1 \
		--go_opt=Mpush/v1/push.proto=github.com/epif4nov/template/internal/generated/push/v1 \
		--go-grpc_out=internal/generated \
		--go-grpc_opt=paths=source_relative \
		--go-grpc_opt=Mtrip/v1/trip_service.proto=github.com/epif4nov/template/internal/generated/trip/v1 \
		--go-grpc_opt=Mpush/v1/push.proto=github.com/epif4nov/template/internal/generated/push/v1 \
		contracts/proto/trip/v1/trip_service.proto \
		contracts/proto/push/v1/push.proto
