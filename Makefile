.PHONY: check check-relay run build

check: check-relay

check-relay:
	cd relay && test -z "$$(gofmt -l . | tee /dev/stderr)"
	cd relay && go vet ./...
	cd relay && go test -race ./...

# Local relay on ws://127.0.0.1:8080/v1/connect; the dev relay pass is "dev-pass".
run:
	cd relay && go run ./cmd/relay -config config.dev.json

# Linux binary for the Lightsail instance (x86_64).
build:
	cd relay && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/relay ./cmd/relay
