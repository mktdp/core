.PHONY: build run clean test install

# Binary name
BINARY=mktdp
OUTPUT_DIR=build

# Build flags
LDFLAGS=-s -w
GOFLAGS=-trimpath

# Default target
all: build

# Build the binary
build:
	@echo "Building $(BINARY)..."
	@mkdir -p $(OUTPUT_DIR)
	go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/$(BINARY) ./cmd/mktdp

# Build static binary (no CGO)
build-static:
	@echo "Building static $(BINARY)..."
	@mkdir -p $(OUTPUT_DIR)
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/$(BINARY) ./cmd/mktdp

# Run the application
run: build
	@echo "Running $(BINARY)..."
	@$(OUTPUT_DIR)/$(BINARY)

# Run with custom flags
run-dev:
	@echo "Running $(BINARY) in dev mode..."
	go run ./cmd/mktdp -addr 127.0.0.1:8080

# Developer convenience: alias for run-dev
dev: run-dev

# Install development tools used for file-watching/hot-reload
install-dev-tools:
	@echo "Installing dev tools: reflex"
	@go install github.com/cespare/reflex@latest
	@echo "Installed reflex. Ensure $(go env GOPATH)/bin is in your PATH."

# Watch source files and re-run the binary on changes (requires reflex)
# Uses: go install github.com/cespare/reflex@latest
watch:
	@which reflex > /dev/null || (echo "reflex not found. Install with: make install-dev-tools" && exit 1)
	@echo "Starting watcher: rebuild & run on .go file changes"
	reflex -r '\.go$$' -s -- sh -c 'go run ./cmd/mktdp -addr 127.0.0.1:8080'

# Install dependencies
deps:
	@echo "Downloading dependencies..."
	go mod download
	go mod verify

# Run tests
test:
	@echo "Running tests..."
	go test -v ./...

# Clean build artifacts
clean:
	@echo "Cleaning..."
	@rm -rf $(OUTPUT_DIR)
	@rm -f $(BINARY)

# Install to system (user-local)
install: build-static
	@echo "Installing to ~/.local/bin/..."
	@mkdir -p ~/.local/bin
	@cp $(OUTPUT_DIR)/$(BINARY) ~/.local/bin/
	@chmod +x ~/.local/bin/$(BINARY)
	@echo "✓ Installed to ~/.local/bin/$(BINARY)"

# Format code
fmt:
	@echo "Formatting code..."
	go fmt ./...

# Run linter
lint:
	@echo "Running linter..."
	@which golangci-lint > /dev/null || (echo "golangci-lint not installed" && exit 1)
	golangci-lint run

# Show help
help:
	@echo "Available targets:"
	@echo "  build         - Build binary"
	@echo "  build-static  - Build static binary (no CGO)"
	@echo "  run           - Build and run"
	@echo "  run-dev       - Run directly with go run"
	@echo "  dev           - Alias for run-dev"
	@echo "  deps          - Download dependencies"
	@echo "  test          - Run tests"
	@echo "  clean         - Remove build artifacts"
	@echo "  install       - Install to ~/.local/bin"
	@echo "  install-dev-tools - Install file-watcher (reflex) for hot reload"
	@echo "  watch         - Run with hot-reload (requires reflex)"
	@echo "  fmt           - Format code"
	@echo "  lint          - Run linter"
