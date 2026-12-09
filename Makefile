GO        ?= go
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT    ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE      ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS   := -s -w -buildid= \
             -X main.version=$(VERSION) \
             -X main.commit=$(COMMIT) \
             -X main.date=$(DATE)
BUILD     := CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)'

# os/arch[/mips-float] targets for release binaries.
TARGETS := linux/amd64 linux/arm64 linux/arm linux/mips/softfloat linux/mipsle/softfloat \
           windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 android/arm64

SPDX := // SPDX-License-Identifier: AGPL-3.0-or-later

.PHONY: all build test race vet fmt fmt-check sh-check license-check header-check deps-check cross clean

all: fmt-check license-check vet test build

build:
	@mkdir -p bin
	$(BUILD) -o bin/ ./cmd/...

# The tests build novra-server and the core's client and run one against
# the other; `go test -short ./...` leaves that out. The installer's own
# test sets up the machine it runs on, and runs only where it is asked to:
#   sudo NOVRA_INSTALL_TEST=1 go test -v -run '^TestInstaller$$' ./internal/e2e
test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

# The shell scripts, the installer among them: people pipe that one into
# whatever `sh` is on their machine.
sh-check:
	shellcheck install.sh scripts/*.sh

license-check: header-check deps-check

# Every Go file starts with the SPDX line.
header-check:
	@bad=$$(find . -name '*.go' -not -path './.git/*' | sort | while read -r f; do \
	  [ "$$(head -n 1 "$$f")" = "$(SPDX)" ] || echo "$$f"; done); \
	if [ -n "$$bad" ]; then echo "missing SPDX header:"; echo "$$bad"; exit 1; fi

# Every linked dependency is permissively licensed.
deps-check:
	@./scripts/check-dep-licenses.sh

cross:
	@set -e; for t in $(TARGETS); do \
	  os=$$(echo $$t | cut -d/ -f1); arch=$$(echo $$t | cut -d/ -f2); mips=$$(echo $$t | cut -d/ -f3); \
	  ext=; [ $$os = windows ] && ext=.exe; \
	  out=dist/novra-server-$$os-$$arch$$ext; \
	  echo "build $$out"; \
	  GOOS=$$os GOARCH=$$arch GOMIPS=$$mips $(BUILD) -o $$out ./cmd/novra-server; \
	done

clean:
	rm -rf bin dist
