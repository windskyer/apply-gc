.DEFAULT_GOAL := help
VERSION ?= release-$(shell date -u +%Y%m%dT%H%M%SZ)
TAIL ?= 100

.PHONY: help init db-init deploy build check migrate up down stop restart logs status health test

help:
	@printf '%s\n' \
	  '首次部署：' \
	  '  make init                 创建 .env 并自动生成三个密钥，保留已有配置' \
	  '  编辑 .env，放入 web/qr.jpg，创建 MySQL 数据库' \
	  '  make db-init              使用生成的私密文件创建数据库和账号' \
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

db-init:
	@./deploy/db-init.sh

deploy:
	@./deploy/release.sh "$(VERSION)"

build:
	docker compose build api

check:
	@./deploy/preflight.sh

migrate:
	docker compose run --rm --no-deps api ./api -migrate

up:
	docker compose up -d --no-build api

stop:
	docker compose stop api

down:
	docker compose down

restart:
	docker compose restart api

logs:
	docker compose logs --follow --tail="$(TAIL)" api

status:
	docker compose ps

health:
	docker compose exec -T api ./api -healthcheck

test:
	cd server && go test -race ./... && go vet ./...
	python3 -m unittest discover -s deploy/tests -v
