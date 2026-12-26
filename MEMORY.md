# MEMORY

## State

- 已部署 commit `e3998d5`（SHA256 `2879dacc...`）至车库 `Debian01`（`bom-stock.service`，SQLite schema 仍为 v3，新增项目确认后物料清单「完整配料版」：位置列、按位置自然排序、合并同元件、本地捡料勾选与筛选、默认隐藏已齐项目的已占用/已购买/缺件/归属成本列并支持按需展开）。
- 最新回滚命令（在 `车库Debian01` 执行，退回上一生产版本 `f5c6a93` 二进制，无数据库迁移）：
  ```bash
  sudo systemctl stop bom-stock.service && sudo cp -p /srv/stacks/bomstock/bin/bom-stock.prev /srv/stacks/bomstock/bin/bom-stock && sudo systemctl start bom-stock.service
  ```

## Notes & gotchas

- **前端嵌入顺序**：前端源码在 `web/`，必须先 `cd web && npm run build` 生成 `internal/web/dist/`，再执行 `go build ./cmd/bom-stock`。
- **SQLite 单写连接**：`modernc.org/sqlite` 使用 `SetMaxOpenConns(1)` 消除锁竞争；持事务期间所有查询必须走 `*sql.Tx`，不能混用连接池 `*sql.DB`，否则会死锁。
- **Go 依赖版本钉死**：`go.mod` 故意固定 `excelize/v2 v2.9.1` 与 `x/text v0.28.0`，更高版本会要求较新 toolchain 指令。
- **内置 `-healthcheck`**：未指定 `HEALTHCHECK_URL` 时默认探测 `127.0.0.1:<port>`；绑定具体网卡 IP（如 `10.99.99.2:9402`）时请通过 `HEALTHCHECK_URL=http://10.99.99.2:9402/api/health` 探测。
- **Debian01 Gitea 地址**：Debian01 仓库远端已更新为 `http://10.99.99.2:9200/everaine/bom-stock.git`（原 `127.0.0.1:9200` 已迁至 `10.99.99.2`）。
- **MeatShell `upload_file`**：目标参数为目录，落盘文件名固定与本地 basename 一致；若需 `.new` 暂存，上传前本地改名或远端改名。

## Run & config

- **生产主机**：车库 `Debian01`（`/srv/stacks/bomstock`）
- **服务管理**：`/etc/systemd/system/bom-stock.service`（`User=everaine`，二进制 `/srv/stacks/bomstock/bin/bom-stock`）
- **监听与数据**：`LISTEN_ADDR=10.99.99.2:9402`，`DATA_DIR=/srv/stacks/bomstock/data`（数据库 `/srv/stacks/bomstock/data/bom_stock.db`，备份 `bom_stock.db.pre-go-20261214`）
- **日常发版**：本地构建 `web` → `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w"` → 上传覆盖 `/srv/stacks/bomstock/bin/bom-stock` → `sudo systemctl restart bom-stock.service`
