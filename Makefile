SHELL := /bin/sh
GO := go
PNPM := pnpm

.PHONY: help deps dev up down logs server migrate seed tenant web-install web-dev lint test build fmt

help:
	@echo "make deps         安装前后端依赖"
	@echo "make dev          启动本地依赖（postgres/redis/minio，需 Docker）"
	@echo "make server       本地运行后端（SQLite 可用 CS_DB_DRIVER=sqlite）"
	@echo "make migrate      执行数据库迁移"
	@echo "make seed         写入演示数据（平台管理员/演示租户）"
	@echo "make web-dev      启动租户后台前端开发服务"
	@echo "make test         Go 单测 + 前端单测"
	@echo "make build        构建后端与两套后台静态资源"
	@echo "make up           一键启动完整容器编排"

deps:
	cd server && $(GO) mod download
	cd web && $(PNPM) install

dev:
	docker compose up -d postgres redis minio

up:
	docker compose up -d --build

down:
	docker compose down

logs:
	docker compose logs -f server

server:
	cd server && $(GO) run ./cmd/server --role=all

migrate:
	cd server && $(GO) run ./cmd/csctl migrate --all

seed:
	cd server && $(GO) run ./cmd/csctl seed --demo

tenant:
	cd server && $(GO) run ./cmd/csctl tenant create --code=$(CODE) --name=$(NAME) --ai-mode=$(AI_MODE)

web-install:
	cd web && $(PNPM) install

web-dev:
	cd web && $(PNPM) dev:admin

web-dev-platform:
	cd web && $(PNPM) dev:platform

fmt:
	cd server && gofmt -w ./cmd ./internal ./pkg
	cd web && $(PNPM) format

lint:
	cd server && go vet ./...
	cd web && $(PNPM) lint

test:
	cd server && $(GO) test ./... -race -coverprofile=cover.out
	cd web && $(PNPM) test

build:
	cd server && $(GO) build -trimpath -ldflags "-s -w" -o bin/server ./cmd/server
	cd web && $(PNPM) build:platform
	cd web && $(PNPM) build:tenant
