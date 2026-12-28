# make build needs Go and Node 22 or newer. Released versions need neither.
VERSION ?= dev

.PHONY: build web test check

build: web
	go build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/vbear ./cmd/vbear

# The editor. Go compiles web/dist into the program.
web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci
	touch web/node_modules

test: web/node_modules
	go test ./...
	cd web && npm run test:unit

# What continuous integration runs, apart from the install test.
check: test
	test -z "$$(gofmt -l cmd internal starter web/*.go)"
	go vet ./...
	python3 -B scripts/test_release.py
	cd web && npx playwright install chromium
	cd web && npm run test:readability && npm run test:system
