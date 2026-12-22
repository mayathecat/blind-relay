.PHONY: install check check-relay check-infra run build loadtest peer

install:
	cd infra && uv sync && npm ci

check: check-relay check-infra

check-relay:
	cd relay && test -z "$$(gofmt -l . | tee /dev/stderr)"
	cd relay && go vet ./...
	cd relay && go test -race ./...

check-infra:
	cd infra && uv run ruff check . && uv run ruff format --check . && uv run mypy && uv run pytest -q
	cd infra && ALERT_EMAIL=admin@example.com npx cdk synth -q
	for f in scripts/*.sh deploy/*.sh; do bash -n "$$f"; done
	! grep -q trusted_proxies deploy/Caddyfile # the relay trusts X-Forwarded-For from Caddy only if Caddy sets it itself

# Local relay on ws://127.0.0.1:8080/v1/connect; the dev relay pass is "dev-pass".
# Its state is in relay/dev/ (not in git), first copied from relay/state.dev.json.
# Admin commands: cd relay && go run ./cmd/relay admin -config config.dev.json help
run:
	mkdir -p relay/dev && test -f relay/dev/state.json || cp relay/state.dev.json relay/dev/state.json
	cd relay && go run ./cmd/relay serve -config config.dev.json

# Linux binary for the Lightsail instance (x86_64).
build:
	cd relay && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/relay ./cmd/relay

# Load test (see docs/load-test.md). RELAY_PASS must be set; ARGS go to the load generator.
loadtest:
	cd relay && go run ./cmd/loadtest $(ARGS)

# Test peer: stdin lines go out as frames, what arrives is printed. ARGS go to the peer,
# e.g. ARGS="-role host" (needs RELAY_PASS) or ARGS="-role client -channel <ID>".
peer:
	cd relay && go run ./cmd/peer $(ARGS)
