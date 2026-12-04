.PHONY: check lint vet fix viva-vet test bench dev dev-mac build-mac build-win clean

BINARY_NAME   := murmur
BUILD_DIR     := build
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0

check: vet fix viva-vet test build-mac build-win

lint: vet fix viva-vet
	$(GOLANGCI_LINT) run ./...

vet:
	go vet ./...

fix:
	go fix -diff ./...

viva-vet:
	go tool viva vet ./...

test:
	go test -race -v ./...

bench:
	go test -run='^$$' -bench=. -benchmem ./internal/...

dev:
	@if [ -d ./cmd/murmur ]; then \
		go tool viva dev ./cmd/murmur; \
	else \
		echo "cmd/murmur not yet created (scheduled for Stage 3 T3-A); skipping."; \
	fi

dev-mac:
	@if [ -d ./cmd/murmur ]; then \
		GOOS=darwin go run ./cmd/murmur; \
	else \
		echo "cmd/murmur not yet created (scheduled for Stage 3 T3-A); skipping."; \
	fi

build-mac:
	go build ./...

build-win:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
	@if [ -d ./cmd/murmur ]; then \
		mkdir -p $(BUILD_DIR); \
		GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
			-trimpath \
			-ldflags="-s -w -H=windowsgui" \
			-o $(BUILD_DIR)/$(BINARY_NAME).exe ./cmd/murmur; \
	fi

clean:
	rm -rf $(BUILD_DIR) dist
