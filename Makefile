.PHONY: build test example

build:
	go build -o bin/sqlc-gen-emela .
	GOOS=wasip1 GOARCH=wasm go build -o bin/sqlc-gen-emela.wasm .

test: build
	go test ./...
	cd example && sqlc diff && emela fmt --check && EMELA_JS_HOST=bun emela test

example: build
	cd example && sqlc generate
