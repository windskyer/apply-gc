.DEFAULT_GOAL := help
VERSION ?= release-$(shell date -u +%Y%m%dT%H%M%SZ)
TAIL ?= 100

.PHONY: help init deploy build check migrate up down stop restart logs status health test frontend

help:
	@printf '%s\n' \
	  '首次部署：' \
	  '  make init                 创建 .env 并自动生成两个密钥，保留已有配置' \
	  '  编辑 .env，创建 MySQL 数据库' \
	  '  make deploy               构建、检查、初始化表、启动并检查健康' \
	  '' \
	  '常用命令：' \
	  '  make deploy VERSION=v0.1.0  指定版本发布' \
	  '  make logs                 查看实时日志（Ctrl+C 退出）' \
	  '  make status               查看容器状态' \
	  '  make health               检查服务健康' \
	  '  make restart              重启服务' \
	  '  make stop                 停止服务' \
	  '  make down                 移除应用容器，不删除外部 MySQL 数据' \
	  '  make test                 运行 Go 和部署脚本测试'

init:
	@./deploy/init.sh

deploy:
	@./deploy/release.sh "$(VERSION)"

build:
	docker compose build apply-gc

check:
	@./deploy/preflight.sh

migrate:
	docker compose run --rm --no-deps apply-gc ./api -migrate

up:
	docker compose up -d --no-build apply-gc

stop:
	docker compose stop apply-gc

down:
	docker compose down

restart:
	docker compose restart apply-gc

logs:
	docker compose logs --follow --tail="$(TAIL)" apply-gc

status:
	docker compose ps

health:
	docker compose exec -T apply-gc ./api -healthcheck

test:
	cd backend && go test -race ./... && go vet ./...
	python3 -m unittest discover -s deploy/tests -v

# Build once and serve the exported pages alongside the Go API.
frontend:
	cd frontend && npm ci && npm run build
	cp -R frontend/out/. web/
