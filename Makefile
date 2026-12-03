BINARY        := fsfootprint
PKG           := ./cmd/fsfootprint
BIN_DIR       := bin
DIST_DIR      := dist
PREFIX        ?= /usr/local
BINDIR        ?= $(PREFIX)/bin
MANDIR        ?= $(PREFIX)/share/man
GO            ?= go
GOFMT         ?= gofmt
DLV           ?= dlv
ARCH          ?= amd64
CGO_ENABLED   ?= 0
VERSION       ?= dev
COMMIT        ?= none
BUILD_DATE    ?= unknown
BUILD_FLAGS   ?= -trimpath
VERSION_FLAGS := -X github.com/Meli0dass/fsfootprint/internal/version.Version=$(VERSION) -X github.com/Meli0dass/fsfootprint/internal/version.Commit=$(COMMIT) -X github.com/Meli0dass/fsfootprint/internal/version.Date=$(BUILD_DATE)
LDFLAGS       ?= -s -w $(VERSION_FLAGS)
DEBUG_LDFLAGS ?= $(VERSION_FLAGS)
DEBUG_GCFLAGS := all=-N -l
ARGS          ?=
TEST_FLAGS    ?=

ifeq ($(OS),Windows_NT)
	EXE := .exe
ifeq ($(MSYSTEM),)
	USE_CMD := 1
endif
else
	EXE :=
endif

.DEFAULT_GOAL := help

.PHONY: help build build-debug build-linux build-linux-debug install uninstall run debug \
	test test-v test-race cover vet vet-linux fmt fmt-check check clean

help:
	$(info Available targets:)
	$(info   make build              Build binary for current host ($(BIN_DIR)/$(BINARY)$(EXE)))
	$(info   make build-debug        Build unoptimized debug binary for current host)
	$(info   make build-linux        Cross-compile Linux binary (ARCH=$(ARCH), CGO_ENABLED=$(CGO_ENABLED)))
	$(info   make build-linux-debug  Cross-compile Linux debug binary for dlv/gdb (ARCH=$(ARCH)))
	$(info   make install            Install $(BINARY) to $(DESTDIR)$(BINDIR) (Linux/Unix))
	$(info   make uninstall          Remove $(BINARY) from $(DESTDIR)$(BINDIR) (Linux/Unix))
	$(info   make run ARGS="..."     Run CLI directly via go run)
	$(info   make debug ARGS="..."   Start Delve debugger on $(PKG))
	$(info   make test               Run unit tests (TEST_FLAGS="..." supported))
	$(info   make test-v             Run unit tests with verbose output)
	$(info   make test-race          Run unit tests with race detector)
	$(info   make cover              Run tests and output coverage summary (coverage.out))
	$(info   make vet                Run go vet for current host)
	$(info   make vet-linux          Run go vet for Linux target (ARCH=$(ARCH)))
	$(info   make fmt                Format Go source files across repository)
	$(info   make fmt-check          Verify Go source formatting (CI check))
	$(info   make check              Run fmt-check, vet, vet-linux, and test)
	$(info   make clean              Remove build artifacts ($(BIN_DIR)/, $(DIST_DIR)/, coverage.out))
ifdef USE_CMD
	@rem
else
	@:
endif

build:
	$(GO) build $(BUILD_FLAGS) -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY)$(EXE) $(PKG)

build-debug:
	$(GO) build -gcflags "$(DEBUG_GCFLAGS)" -ldflags "$(DEBUG_LDFLAGS)" -o $(BIN_DIR)/$(BINARY)-debug$(EXE) $(PKG)

build-linux: export GOOS := linux
build-linux: export GOARCH := $(ARCH)
build-linux: export CGO_ENABLED := $(CGO_ENABLED)
build-linux:
	$(GO) build $(BUILD_FLAGS) -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(BINARY)-linux-$(ARCH) $(PKG)

build-linux-debug: export GOOS := linux
build-linux-debug: export GOARCH := $(ARCH)
build-linux-debug: export CGO_ENABLED := $(CGO_ENABLED)
build-linux-debug:
	$(GO) build -gcflags "$(DEBUG_GCFLAGS)" -ldflags "$(DEBUG_LDFLAGS)" -o $(DIST_DIR)/$(BINARY)-linux-$(ARCH)-debug $(PKG)

install: build
ifdef USE_CMD
	@echo make install targets Linux hosts; cross-compile with "make build-linux" and copy $(DIST_DIR)/$(BINARY)-linux-$(ARCH) to /usr/local/bin/$(BINARY).
	@exit /b 1
else
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 "$(BIN_DIR)/$(BINARY)$(EXE)" "$(DESTDIR)$(BINDIR)/$(BINARY)$(EXE)"
	install -d "$(DESTDIR)$(MANDIR)/man1"
	install -m 0644 "man/fsfootprint.1" "$(DESTDIR)$(MANDIR)/man1/fsfootprint.1"
endif

uninstall:
ifdef USE_CMD
	@echo make uninstall targets Linux hosts.
	@exit /b 1
else
	rm -f "$(DESTDIR)$(BINDIR)/$(BINARY)$(EXE)" "$(DESTDIR)$(MANDIR)/man1/fsfootprint.1"
endif

run:
	$(GO) run $(PKG) $(ARGS)

debug:
	$(DLV) debug $(PKG) -- $(ARGS)

test:
	$(GO) test $(TEST_FLAGS) ./...

test-v:
	$(GO) test -v $(TEST_FLAGS) ./...

test-race:
	$(GO) test -race $(TEST_FLAGS) ./...

cover:
	$(GO) test -coverprofile=coverage.out $(TEST_FLAGS) ./...
	$(GO) tool cover -func=coverage.out

vet:
	$(GO) vet ./...

vet-linux: export GOOS := linux
vet-linux: export GOARCH := $(ARCH)
vet-linux:
	$(GO) vet ./...

fmt:
	$(GOFMT) -w .

fmt-check:
ifdef USE_CMD
	@powershell -NoProfile -Command "$$f = & $(GOFMT) -l .; if ($$f) { $$f; exit 1 }"
else
	@files="$$($(GOFMT) -l .)"; if [ -n "$$files" ]; then echo "$$files"; exit 1; fi
endif

check: fmt-check vet vet-linux test

clean:
ifdef USE_CMD
	@powershell -NoProfile -Command "Remove-Item -Recurse -Force -ErrorAction SilentlyContinue '$(BIN_DIR)','$(DIST_DIR)','coverage.out'; Get-ChildItem -Recurse -Filter '*.test' -ErrorAction SilentlyContinue | Remove-Item -Force"
else
	rm -rf "$(BIN_DIR)" "$(DIST_DIR)" coverage.out
	find . -name '*.test' -delete
endif
