.PHONY: check lint lint-win vet fix viva-vet test test-purego bench dev dev-mac build-mac build-win release-win size-report clean

BINARY_NAME       := murmur
BUILD_DIR         := build
WIN_LDFLAGS       := -s -w -buildid= -H=windowsgui
PUREGO_PKGS       := ./internal/model/... ./internal/config/... ./internal/collector/... ./internal/ui/theme/... ./internal/platform/...
GOLANGCI_LINT_PKG := github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOLANGCI_LINT     ?= go run $(GOLANGCI_LINT_PKG)

check: vet fix viva-vet test test-purego build-mac build-win

lint: vet fix viva-vet
	$(GOLANGCI_LINT) run ./...

lint-win:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go fix -diff ./...
	@set -eu; \
	tmpdir="$$(mktemp -d)"; \
	trap 'rm -rf "$$tmpdir"' EXIT; \
	GOOS= GOARCH= GOBIN="$$tmpdir" go install $(GOLANGCI_LINT_PKG); \
	GOOS= GOARCH= go build -o "$$tmpdir/viva" github.com/vivaui/viva/cmd/viva; \
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 "$$tmpdir/viva" vet ./...; \
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 "$$tmpdir/golangci-lint" run ./...

vet:
	go vet ./...

fix:
	go fix -diff ./...

viva-vet:
	go tool viva vet ./...

test:
	go test -race -v ./...

test-purego:
	CGO_ENABLED=0 go test $(PUREGO_PKGS)

bench:
	go test -run='^$$' -bench=. -benchmem ./internal/...

dev:
	go tool viva dev ./cmd/murmur

dev-mac:
	GOOS=darwin go run ./cmd/murmur

build-mac:
	go build ./...

release-win:
	@mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
		-trimpath \
		-ldflags="$(WIN_LDFLAGS)" \
		-o $(BUILD_DIR)/$(BINARY_NAME).exe ./cmd/murmur

build-win:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
	@$(MAKE) --no-print-directory release-win

size-report: release-win
	@set -eu; \
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
		-trimpath \
		-ldflags="-H=windowsgui" \
		-o $(BUILD_DIR)/$(BINARY_NAME)-unstripped.exe ./cmd/murmur; \
	trap 'rm -f "$(BUILD_DIR)/$(BINARY_NAME)-unstripped.exe"' EXIT; \
	stripped=$$(wc -c < "$(BUILD_DIR)/$(BINARY_NAME).exe" | tr -d ' '); \
	unstripped=$$(wc -c < "$(BUILD_DIR)/$(BINARY_NAME)-unstripped.exe" | tr -d ' '); \
	awk -v s="$$stripped" -v u="$$unstripped" 'BEGIN { \
		printf "murmur.exe (stripped):   %10d B (%.2f MiB)\n", s, s/1048576; \
		printf "murmur.exe (unstripped): %10d B (%.2f MiB)\n", u, u/1048576; \
	}'; \
	echo "Top 15 on-disk (T/R/D) packages via go tool nm -size:"; \
	go tool nm -size "$(BUILD_DIR)/$(BINARY_NAME)-unstripped.exe" | awk ' \
		NF >= 4 && ($$3 == "T" || $$3 == "t" || $$3 == "R" || $$3 == "r" || $$3 == "D" || $$3 == "d") { \
			sz = $$2 + 0; name = $$4; \
			if (name ~ /^(type|go):/) { \
				split(name, a, ":"); pkg = a[1] ":"; \
			} else { \
				slash = 0; \
				for (i = length(name); i >= 1; i--) { \
					if (substr(name, i, 1) == "/") { slash = i; break; } \
				} \
				rest = substr(name, slash + 1); \
				dot = index(rest, "."); \
				pkg = (dot > 0) ? substr(name, 1, slash + dot - 1) : name; \
			} \
			tot[pkg] += sz; sum += sz; \
		} \
		END { \
			for (p in tot) printf "%10d %6.1f KiB %5.2f%%  %s\n", tot[p], tot[p]/1024, (sum > 0 ? tot[p]*100/sum : 0), p; \
		}' | sort -rn | head -n 15

clean:
	rm -rf $(BUILD_DIR) dist
