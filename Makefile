.PHONY: check lint lint-win vet fix viva-vet test test-purego test-allocs bench run dev dev-mac build build-mac build-win release-win size-report clean

BINARY_NAME       := murmur
BUILD_DIR         := build
WIN_ARCH          ?= amd64
PUREGO_PKGS       := ./assets/... ./internal/model/... ./internal/config/... ./internal/collector/... ./internal/ui/theme/... ./internal/platform/...
GOLANGCI_LINT_PKG := github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOLANGCI_LINT     ?= go run $(GOLANGCI_LINT_PKG)

ifeq ($(OS),Windows_NT)
  HOST_OS    := windows
  SHELL_BASE := $(lastword $(notdir $(subst \,/,$(SHELL))))
  ifneq (,$(filter pwsh pwsh.exe PWSH PWSH.EXE powershell powershell.exe PowerShell.exe POWERSHELL POWERSHELL.EXE,$(SHELL_BASE)))
    $(error Windows Makefile recipes require cmd.exe or a POSIX shell such as Git Bash sh.exe; unsupported SHELL=$(SHELL))
  endif
  ifneq (,$(filter cmd cmd.exe Cmd.exe CMD CMD.EXE command.com COMMAND.COM,$(SHELL_BASE)))
    IS_CMD := 1
  endif
  # Match CI pure-Go runs on Windows; override with
  # `make test CGO_ENABLED=1 TEST_FLAGS="-race -v"` when a C compiler is available.
  export CGO_ENABLED ?= 0
  TEST_FLAGS ?= -v
else
  HOST_OS    := $(shell uname -s | tr '[:upper:]' '[:lower:]')
  TEST_FLAGS ?= -race -v
endif

check: vet fix viva-vet test test-purego test-allocs build build-win

lint: vet fix viva-vet
	$(GOLANGCI_LINT) run ./...

# Keep cross-target rules (lint-win, build-win) prerequisite-free so target-specific exports never leak.
ifeq ($(HOST_OS),windows)
lint-win: export GOOS := windows
lint-win: export GOARCH := $(WIN_ARCH)
lint-win: export CGO_ENABLED := 0
lint-win:
	go vet ./...
	go fix -diff ./...
	go tool viva vet ./...
	$(GOLANGCI_LINT) run ./...
else
lint-win:
	GOOS=windows GOARCH=$(WIN_ARCH) CGO_ENABLED=0 go vet ./...
	GOOS=windows GOARCH=$(WIN_ARCH) CGO_ENABLED=0 go fix -diff ./...
	@set -eu; \
	tmpdir="$$(mktemp -d)"; \
	trap 'rm -rf "$$tmpdir"' EXIT; \
	GOOS= GOARCH= GOBIN="$$tmpdir" go install $(GOLANGCI_LINT_PKG); \
	GOOS= GOARCH= go build -o "$$tmpdir/viva" github.com/vivaui/viva/cmd/viva; \
	GOOS=windows GOARCH=$(WIN_ARCH) CGO_ENABLED=0 "$$tmpdir/viva" vet ./...; \
	GOOS=windows GOARCH=$(WIN_ARCH) CGO_ENABLED=0 "$$tmpdir/golangci-lint" run ./...
endif

vet:
	go vet ./...

fix:
	go fix -diff ./...

viva-vet:
	go tool viva vet ./...

test:
	go test $(TEST_FLAGS) ./...

test-purego: export CGO_ENABLED := 0
test-purego:
	go test $(PUREGO_PKGS)

test-allocs:
	go test -count=1 -run "ZeroAlloc|HeapStability" ./internal/...

bench:
	go test -run="^$$" -bench=. -benchmem ./internal/...

run:
	go run ./cmd/murmur

dev:
	go tool viva dev ./cmd/murmur

dev-mac:
ifeq ($(HOST_OS),darwin)
	go run ./cmd/murmur
else
	@echo dev-mac requires macOS. Run make run on $(HOST_OS) instead.
	@exit 1
endif

build:
	go build ./...

build-mac:
ifeq ($(HOST_OS),darwin)
	go build ./...
else
	@echo build-mac requires macOS. Run make build or make build-win on $(HOST_OS) instead.
	@exit 1
endif

# Keep build-win prerequisite-free so target-specific exports never leak.
build-win: export GOOS := windows
build-win: export GOARCH := $(WIN_ARCH)
build-win: export CGO_ENABLED := 0
build-win:
	go build ./...

release-win:
ifeq ($(IS_CMD),1)
	@if not exist "$(subst /,\,$(BUILD_DIR))" mkdir "$(subst /,\,$(BUILD_DIR))"
else
	@mkdir -p "$(BUILD_DIR)"
endif
	go tool viva build --target windows --arch $(WIN_ARCH) -o $(BUILD_DIR)/$(BINARY_NAME).exe

ifeq ($(IS_CMD),1)
size-report:
	@echo size-report requires a POSIX shell such as Git Bash or MSYS2 on Windows.
	@exit 1
else
size-report: release-win
	@set -eu; \
	GOOS=windows GOARCH=$(WIN_ARCH) CGO_ENABLED=0 go build \
		-trimpath \
		-ldflags="-buildid= -H=windowsgui" \
		-o $(BUILD_DIR)/$(BINARY_NAME)-unstripped.exe ./cmd/murmur; \
	trap 'rm -f "$(BUILD_DIR)/$(BINARY_NAME)-unstripped.exe"' EXIT; \
	stripped=$$(wc -c < "$(BUILD_DIR)/$(BINARY_NAME).exe" | tr -d ' '); \
	unstripped=$$(wc -c < "$(BUILD_DIR)/$(BINARY_NAME)-unstripped.exe" | tr -d ' '); \
	awk -v s="$$stripped" -v u="$$unstripped" 'BEGIN { \
		printf "murmur.exe (release w/ icon & PE info): %10d B (%.2f MiB)\n", s, s/1048576; \
		printf "murmur.exe (unstripped):                %10d B (%.2f MiB)\n", u, u/1048576; \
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
endif

clean:
ifeq ($(IS_CMD),1)
	@if exist "$(subst /,\,$(BUILD_DIR))" rmdir /s /q "$(subst /,\,$(BUILD_DIR))"
	@if exist dist rmdir /s /q dist
else
	rm -rf "$(BUILD_DIR)" dist
endif
