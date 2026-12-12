COMPOSE    := docker-compose -f deploy/docker-compose.yml -p paylens
PROFILES   := --profile infra --profile app
TEST_MYSQL := paylens:paylens@tcp(127.0.0.1:3306)

.PHONY: proto build test test-integration keys up-infra up down reset logs smoke

proto:
	buf lint
	buf generate

build:
	go build ./...

test:
	go test ./...

test-integration:
	PAYLENS_TEST_MYSQL='$(TEST_MYSQL)' go test -count=1 -run Integration ./...

keys:
	go run ./tools/devkeys -out deploy/dev-keys

deploy/dev-keys/jwt_private.pem:
	go run ./tools/devkeys -out deploy/dev-keys

up-infra:
	$(COMPOSE) --profile infra up -d --wait

up: deploy/dev-keys/jwt_private.pem
	$(COMPOSE) $(PROFILES) up -d --build --wait

down:
	$(COMPOSE) $(PROFILES) down

reset:
	$(COMPOSE) $(PROFILES) down -v

logs:
	$(COMPOSE) $(PROFILES) logs -f --tail=100

smoke:
	./scripts/smoke.sh
