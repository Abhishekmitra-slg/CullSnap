.PHONY: test run dev lint build package

APP_NAME := CullSnap
VERSION ?= dev
SRC := .

test:
	go test ./internal/...

run dev:
	bash scripts/wails.sh dev

lint:
	go fmt ./...
	go vet ./...

build: lint
	VERSION="$(VERSION)" bash scripts/wails.sh build -m -ldflags "-X main.version=$(VERSION)"
ifeq ($(shell uname),Darwin)
	@echo "Ad-hoc signing macOS app bundle..."
	codesign --force --deep --sign - build/bin/CullSnap.app
endif

package:
	./scripts/package.sh
