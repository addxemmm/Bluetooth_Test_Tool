.DEFAULT_GOAL := help
SHELL := /bin/bash

VERSION ?= $(shell cat VERSION 2>/dev/null || echo 0.0.0)
GO ?= go
NPM ?= npm
COMPOSE ?= docker compose
COMPOSE_FILE := deploy/docker/docker-compose.yml
ENV_FILE ?= .env
COMPOSE_ENV := $(if $(wildcard $(ENV_FILE)),--env-file $(ENV_FILE),)
SMOKE_URL ?= http://127.0.0.1:18081

.PHONY: help web-deps web build test vet fmt fmt-check py-check sh-check check run install doctor docker up down logs smoke deploy clean distclean

help:
	@echo "Bluetooth Test Tool $(VERSION) — available targets:"
	@echo "  web-deps   Install frontend dependencies if node_modules is missing"
	@echo "  web        Build Vue frontend into web/dist"
	@echo "  build      Build frontend, embed it and compile bin/bluetooth-test-tool"
	@echo "  test       Run Go unit/API tests with -race"
	@echo "  vet        Run go vet"
	@echo "  fmt        Format Go sources with gofmt"
	@echo "  fmt-check  Verify Go formatting"
	@echo "  py-check   Verify Python helper and deploy script syntax"
	@echo "  sh-check   Verify shell script syntax with bash -n"
	@echo "  check      Run fmt-check, vet, test, py-check, sh-check and frontend build"
	@echo "  run        Build and run locally with scripts/run.sh --no-build"
	@echo "  install    One-command Docker install/start with scripts/install.sh"
	@echo "  doctor     Run read-only Linux host pre-flight checks"
	@echo "  docker     Build the Docker image ($(COMPOSE_FILE))"
	@echo "  up         Build and start with Docker Compose"
	@echo "  down       Stop Docker Compose (keeps bt-data volume)"
	@echo "  logs       Follow container logs"
	@echo "  smoke      Run scripts/smoke.sh against $(SMOKE_URL)"
	@echo "  deploy     Deploy to a remote host with scripts/deploy_to_remote.py --up --smoke"
	@echo "  clean      Remove local build artifacts"
	@echo "  distclean  Remove build artifacts and web/node_modules"

web-deps:
	@if [ ! -d web/node_modules ]; then \
		echo "[*] installing frontend dependencies"; \
		if [ -f web/package-lock.json ]; then \
			cd web && $(NPM) ci --no-audit --no-fund; \
		else \
			cd web && $(NPM) install --no-audit --no-fund; \
		fi; \
	fi

web: web-deps
	cd web && $(NPM) run build

build: web
	@mkdir -p internal/webui/dist bin
	@find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete
	@cp -r web/dist/. internal/webui/dist/
	@$(GO) build -trimpath -ldflags "-s -w" -o bin/bluetooth-test-tool ./cmd/server
	@echo "[ok] built bin/bluetooth-test-tool"

test:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal version.go

fmt-check:
	@files="$$(gofmt -l cmd internal version.go)"; \
	if [ -n "$$files" ]; then \
		echo "[!] gofmt required for:"; echo "$$files"; exit 1; \
	fi
	@echo "[ok] gofmt clean"

py-check:
	python3 -m py_compile deploy/helper/bt_helper.py scripts/deploy_to_remote.py

sh-check:
	bash -n scripts/*.sh deploy/docker/entrypoint.sh

check: fmt-check vet test py-check sh-check web

run: build
	bash scripts/run.sh --no-build

install:
	bash scripts/install.sh

doctor:
	bash scripts/doctor.sh

docker:
	$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) build

up: docker
	$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) up -d

down:
	$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) down

logs:
	$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) logs -f --tail 200 bluetooth-test-tool

smoke:
	bash scripts/smoke.sh $(SMOKE_URL)

deploy:
	python3 scripts/deploy_to_remote.py --up --smoke

clean:
	rm -rf bin web/dist
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete 2>/dev/null || true

distclean: clean
	rm -rf web/node_modules
