.PHONY: build build-router test lint lint-install fmt tidy run deploy

BIN_DIR := bin
BIN     := $(BIN_DIR)/bot

build:
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN) ./cmd/bot

# Cross-compile под AX3200 (MediaTek MT7622B, ARM64).
# -s -w убирают symbol table и DWARF — бинарь ужимается ~в 2 раза.
build-router:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
		go build -ldflags="-s -w" -o $(BIN_DIR)/bot-arm64 ./cmd/bot
	@ls -lh $(BIN_DIR)/bot-arm64

test:
	go test -race -count=1 ./...

# Линтер обязателен; версия — единственный источник и для CI (ci.yml зовёт
# make lint-install): другая версия = другой набор линтеров при default: all
# (.golangci.yml) — локально зелено, в CI красно. Поставить нужную: make lint-install.
GOLANGCI_VERSION := v2.15.0

lint:
	@command -v golangci-lint >/dev/null || \
		{ echo "golangci-lint не установлен — make lint-install"; exit 1; }
	@v="v$$(golangci-lint version --short)"; [ "$$v" = "$(GOLANGCI_VERSION)" ] || \
		{ echo "golangci-lint $$v, нужен $(GOLANGCI_VERSION) — make lint-install"; exit 1; }
	go vet ./...
	golangci-lint run ./...

lint-install:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)

# Автоформат: gofumpt + goimports (настройки — в .golangci.yml).
fmt:
	golangci-lint fmt ./...

tidy:
	go mod tidy

run: build
	$(BIN)

# Залить на роутер только изменившиеся артефакты (идемпотентно) и
# перезапустить бота лишь при необходимости. Таргет — env-файл в deploy/env/:
#   make deploy TARGET=ax3200
# Куда коннектиться — из шапки deploy/env/<target>.env. Детали в deploy/deploy.sh.
deploy:
	@chmod +x deploy/deploy.sh
	./deploy/deploy.sh $(TARGET)
