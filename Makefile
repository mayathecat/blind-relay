.PHONY: install check check-relay check-infra check-chat run build loadtest chat

install:
	cd infra && uv sync && npm ci

check: check-relay check-infra check-chat

check-relay:
	cd relay && test -z "$$(gofmt -l . | tee /dev/stderr)"
	cd relay && go vet ./...
	cd relay && go test -race ./...

check-chat:
	cd examples/chat/host && test -z "$$(gofmt -l . | tee /dev/stderr)"
	cd examples/chat/host && go vet ./...
	cd examples/chat/host && go test -race ./...
	node --test examples/chat/web/chat.test.js

check-infra:
	@test -d infra/node_modules || { echo 'Run make install first (it installs the CDK CLI in infra/).' >&2; exit 1; }
	cd infra && uv run ruff check . && uv run ruff format --check . && uv run mypy && uv run pytest -q
	cd infra && ALERT_EMAIL=admin@example.com RELAY_DOMAIN=example.com RELAY_ZONE_ID=Z0000000000EXAMPLE npx cdk synth -q
	cd infra && ALERT_EMAIL=admin@example.com npx cdk synth -q # without a domain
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

# The sample chat's host (examples/chat): needs RELAY_PASS; prints the pairing link for the
# browser. ARGS go to the host, e.g. ARGS="-url wss://relay.example.com/v1/connect".
chat:
	cd examples/chat/host && go run . $(ARGS)
