.PHONY: check web fmt vet test build build-windows clean kopia

WEB_DIST := internal/webui/dist
KOPIA_BIN := $(CURDIR)/bin/kopia

web:
	cd web && npm ci && npm run build
	test -s $(WEB_DIST)/index.html

fmt:
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then \
		echo "gofmt needed on:"; \
		echo "$$out"; \
		exit 1; \
	fi

vet:
	go vet ./...

kopia: bin/kopia

bin/kopia:
	bash scripts/fetch-kopia.sh linux bin/kopia

test: bin/kopia
	ORDER_REQUIRE_KOPIA=1 KOPIA_BIN=$(KOPIA_BIN) go test ./...

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/orderd ./cmd/orderd
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/order-agent ./cmd/order-agent
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/order-recover ./cmd/order-recover

build-windows:
	mkdir -p bin/windows
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/windows/orderd.exe ./cmd/orderd
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/windows/order-agent.exe ./cmd/order-agent
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/windows/order-recover.exe ./cmd/order-recover

check: web fmt vet test build
	@echo check ok

clean:
	rm -rf bin $(WEB_DIST)
