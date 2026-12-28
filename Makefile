.PHONY: up down logs test lint gateway-test control-test bench seed demo kind-up kind-smoke kind-down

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

kind-up:
	./scripts/kind-up.sh

kind-smoke:
	./scripts/k8s-smoke.sh

kind-down:
	kind delete cluster --name $${KIND_CLUSTER_NAME:-rate-limiter}
