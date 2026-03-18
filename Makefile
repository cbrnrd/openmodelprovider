.PHONY: build test lint fmt vet clean tidy

BINARY := openmodelprovider

# Default target
all: fmt vet lint test build

# Build the server binary
build:
	go build -o bin/$(BINARY) ./cmd/$(BINARY)

# Run tests
test:
	go test -race -cover ./...

# Run golangci-lint (install: https://golangci-lint.run/welcome/install/)
lint:
	golangci-lint run ./...

# Format code
fmt:
	gofmt -s -w .

# Run go vet
vet:
	go vet ./...

# Tidy module dependencies
tidy:
	go mod tidy

# Remove build artifacts
clean:
	rm -rf bin/
	go clean ./...
