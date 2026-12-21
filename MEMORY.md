# MEMORY

## State

- 已部署 commit `f5c6a93` 至车库 `Debian01`（`bom-stock.service`，含 SQLite schema v3 迁移：按类别默认损耗 `loss_categories`、元件三态 `loss_mode`、项目额外损耗 `project_losses`、草稿预计与单板均摊成本；项目 #4「射频管家」已无损退回 22 项占用共 149 件并重置为草稿，保留全部 24 行绑定）。
- 最新回滚命令（在 `车库Debian01` 执行，退回上一个 Go 二进制并还原 v3 迁移前数据库）：
  ```bash
  sudo systemctl stop bom-stock.service && sudo cp -p /srv/stacks/bomstock/bin/bom-stock.prev /srv/stacks/bomstock/bin/bom-stock && sudo cp -p /srv/stacks/bomstock/data/bom_stock.db.pre-v3-20261221 /srv/stacks/bomstock/data/bom_stock.db && sudo rm -f /srv/stacks/bomstock/data/bom_stock.db-wal /srv/stacks/bomstock/data/bom_stock.db-shm && sudo systemctl start bom-stock.service
  ```

## Notes & gotchas

- **前端嵌入顺序**：前端源码在 `web/`，必须先 `cd web && npm run build` 生成 `internal/web/dist/`，再执行 `go build ./cmd/bom-stock`。
- **SQLite 单写连接**：`modernc.org/sqlite` 使用 `SetMaxOpenConns(1)` 消除锁竞争；持事务期间所有查询必须走 `*sql.Tx`，不能混用连接池 `*sql.DB`，否则会死锁。
- **Go 依赖版本钉死**：`go.mod` 故意固定 `excelize/v2 v2.9.1` 与 `x/text v0.28.0`，更高版本会要求较新 toolchain 指令。
- **内置 `-healthcheck`**：未指定 `HEALTHCHECK_URL` 时默认探测 `127.0.0.1:<port>`；绑定具体网卡 IP（如 `10.99.99.2:9402`）时请通过 `HEALTHCHECK_URL=http://10.99.99.2:9402/api/health` 探测。
- **Debian01 Gitea 地址**：Debian01 仓库远端已更新为 `http://10.99.99.2:9200/everaine/bom-stock.git`（原 `127.0.0.1:9200` 已迁至 `10.99.99.2`）。
- **UI 实机验证**：本次 v3 改动因本机无 Chrome/Chromium 仅通过 `vue-tsc`、Vite 构建与端到端 HTTP 接口验证，桌面/375px 移动端视觉渲染及 Safari/iOS 真机待实测。
- **MeatShell `upload_file`**：目标参数为目录，落盘文件名固定与本地 basename 一致；若需 `.new` 暂存，上传前本地改名或远端改名。

## Run & config

- **生产主机**：车库 `Debian01`（`/srv/stacks/bomstock`）
- **服务管理**：`/etc/systemd/system/bom-stock.service`（`User=everaine`，二进制 `/srv/stacks/bomstock/bin/bom-stock`）
- **监听与数据**：`LISTEN_ADDR=10.99.99.2:9402`，`DATA_DIR=/srv/stacks/bomstock/data`（数据库 `/srv/stacks/bomstock/data/bom_stock.db`，备份 `bom_stock.db.pre-go-20261214`）
- **日常发版**：本地构建 `web` → `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w"` → 上传覆盖 `/srv/stacks/bomstock/bin/bom-stock` → `sudo systemctl restart bom-stock.service`
