.PHONY: up down logs test lint gateway-test control-test bench seed demo

COMPOSE ?= docker compose

up:
	$(COMPOSE) up --build -d

down:
	$(COMPOSE) down -v

logs:
	$(COMPOSE) logs -f --tail=100

gateway-test:
	cd gateway && go test ./... -race -count=1

control-test:
	cd control-plane && npm test

test: gateway-test control-test

lint:
	cd gateway && golangci-lint run ./...
	cd control-plane && npm run lint && npm run typecheck

seed:
	./scripts/demo.sh

demo: up seed

bench:
	./scripts/bench.sh
