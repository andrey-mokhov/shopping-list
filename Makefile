.PHONY: help generate generate-go generate-ts test build clean

GO ?= go
NPM ?= npm
BIN_DIR := bin

help: ## Показать доступные команды
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-20s %s\n", $$1, $$2}'

generate: generate-go ## Сгенерировать код из OpenAPI-спецификации

generate-go: ## Сгенерировать Go-интерфейсы и модели (Echo + strict-server)
	$(GO) tool oapi-codegen -config api/oapi-codegen.yaml api/openapi.yaml

generate-ts: ## Сгенерировать TypeScript-типы из api/openapi.yaml в web/src/api/schema.d.ts
	cd web && $(NPM) run generate:api

test: ## Запустить все тесты (Go + web)
	$(GO) test -race ./...
	@if [ -f web/package.json ]; then cd web && $(NPM) test; fi

build: ## Собрать Go-бинарник сервера
	@mkdir -p $(BIN_DIR)
	$(GO) build -o $(BIN_DIR)/shopping-list ./cmd/server

clean: ## Удалить артефакты сборки
	rm -rf $(BIN_DIR) coverage.out coverage.html
