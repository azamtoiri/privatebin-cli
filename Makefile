.PHONY: help build run install uninstall test test-race cover fmt vet lint tidy check clean

.DEFAULT_GOAL := help
env=.env

BINARY   ?= pbcli
BIN_DIR  ?= bin
PREFIX   ?= $(HOME)/.local
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X privatebin-cli/cmd.version=$(VERSION)
ARGS     ?=

help:
	@echo "Доступные команды:"
	@awk 'BEGIN {FS = ":.*##"; printf "\n\033[1;36mИспользование:\033[0m\n  make \033[36m<цель>\033[0m [переменные...]\n\n\033[1;35mЦели:\033[0m\n"} /^[a-zA-Z_-]+:.*?##/ { printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

##@ Сборка
build: ## Собрать бинарник в bin/pbcli
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) .

run: ## Запустить CLI (make run ARGS="--help")
	go run -ldflags "$(LDFLAGS)" . $(ARGS)

install: build ## Установить в ~/.local/bin (PREFIX=/usr/local для системной установки)
	install -d $(PREFIX)/bin
	install -m 0755 $(BIN_DIR)/$(BINARY) $(PREFIX)/bin/$(BINARY)
	@echo "Установлено: $(PREFIX)/bin/$(BINARY)"

uninstall: ## Удалить установленный бинарник из PREFIX/bin
	rm -f $(PREFIX)/bin/$(BINARY)

##@ Тестирование
test: ## Запуск тестов
	go test ./...

test-race: ## Запуск тестов с race-детектором
	go test -race ./...

cover: ## Тесты с отчётом покрытия (coverage.out)
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

##@ Качество кода
fmt: ## Форматирование кода
	gofmt -s -w .

vet: ## go vet
	go vet ./...

lint: ## golangci-lint
	golangci-lint run ./...

tidy: ## go mod tidy
	go mod tidy

check: fmt vet lint test ## fmt + vet + lint + test

##@ Прочее
clean: ## Удалить артефакты сборки
	rm -rf $(BIN_DIR) coverage.out
