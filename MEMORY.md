# MEMORY

## State

- 已完成 Go 1.24 + Vue 3/TS 单二进制重构，并已替换车库 `Debian01` 原 Docker 部署为 `systemd` 原生单二进制服务（`bom-stock.service`），原数据库全部 48 种元件 / 57 条流水 / 2 个草稿项目无损迁移。
- 最新回滚命令（在 `车库Debian01` 执行，退回旧版 Python Docker 容器与迁移前数据库）：
  ```bash
  sudo systemctl disable --now bom-stock.service && \
  sudo cp -p /srv/stacks/bomstock/data/bom_stock.db.pre-go-20261214 /srv/stacks/bomstock/data/bom_stock.db && \
  sudo docker tag bom-stock:rollback-python-20261214 bom-stock:latest && \
  sudo docker compose -f /srv/stacks/bomstock/docker-compose.yml.pre-go-20261214 -f /srv/stacks/bomstock/docker-compose.override.yml up -d
  ```

## Notes & gotchas

- **前端嵌入顺序**：前端源码在 `web/`，必须先 `cd web && npm run build` 生成 `internal/web/dist/`，再执行 `go build ./cmd/bom-stock`。
- **SQLite 单写连接**：`modernc.org/sqlite` 使用 `SetMaxOpenConns(1)` 消除锁竞争；持事务期间所有查询必须走 `*sql.Tx`，不能混用连接池 `*sql.DB`，否则会死锁。
- **Go 依赖版本钉死**：`go.mod` 故意固定 `excelize/v2 v2.9.1` 与 `x/text v0.28.0`，更高版本会要求较新 toolchain 指令。
- **内置 `-healthcheck`**：未指定 `HEALTHCHECK_URL` 时默认探测 `127.0.0.1:<port>`；绑定具体网卡 IP（如 `10.99.99.2:9402`）时请通过 `HEALTHCHECK_URL=http://10.99.99.2:9402/api/health` 探测。
- **Debian01 Gitea 地址**：Debian01 仓库远端已更新为 `http://10.99.99.2:9200/everaine/bom-stock.git`（原 `127.0.0.1:9200` 已迁至 `10.99.99.2`）。
- **Safari / iOS 实机**：UI 已在 Headless Chromium 1440×900 与 375×812 验证，Safari/iOS 真机未实测。

## Run & config

- **生产主机**：车库 `Debian01`（`/srv/stacks/bomstock`）
- **服务管理**：`/etc/systemd/system/bom-stock.service`（`User=everaine`，二进制 `/srv/stacks/bomstock/bin/bom-stock`）
- **监听与数据**：`LISTEN_ADDR=10.99.99.2:9402`，`DATA_DIR=/srv/stacks/bomstock/data`（数据库 `/srv/stacks/bomstock/data/bom_stock.db`，备份 `bom_stock.db.pre-go-20261214`）
- **日常发版**：本地构建 `web` → `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w"` → 上传覆盖 `/srv/stacks/bomstock/bin/bom-stock` → `sudo systemctl restart bom-stock.service`
