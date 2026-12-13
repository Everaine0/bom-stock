# 元件仓 · 元器件库存 & 立创 BOM 对比工具

一个局域网共享的单二进制 Web 工具（Go 1.24 + Vue 3 / TypeScript + SQLite）：维护元器件库存，上传立创 EDA 导出的 BOM，自动对比计算**剩余量 / 缺件**，支持同类型别名与单位等价匹配（`0.1uF = 100nF = 104`、`1M = 1000kΩ`、`10mΩ = 0.01Ω`、`4R7 = 4.7Ω`），可配置损耗比、项目状态流转（草稿 / 进行中 / 已完成 / 关闭退料）、采购补缺与精准成本核算、收益毛利统计、一键 JSON 备份恢复。

## 核心功能

- **元件库**：归一化名称 + 封装唯一；支持电阻 / 电容 / 电感等价别名自动生成与搜索单位等价匹配；手动入库/出库（原子防负库存）；自动分配槽位位置（`前缀+盒子-槽位`）；独立预警阈值与三档状态（正常 / 预警 / 缺货）；触屏友好的封装预设芯片选择器（支持清空默认预设）。
- **立创 BOM 解析与匹配**：支持 `.xlsx` / `.csv`（UTF-8 / GBK 自动识别），全列扫描表头并自动过滤汇总行；严格按 `精确名称 > 别名 > 规范值` 优先级匹配，兼容 `0603` / `R0603` / `R0402_1` 等立创常见封装变体；草稿阶段支持**重新匹配**与**一键批量建新元件**。
- **项目生命周期与精准成本核算**：
  - `草稿 → 进行中`（确认项目）：原子占用库存，按占用时元件单价快照计入项目元件成本；
  - `采购自动补缺`：缺件公式统一为 `max(0, total_needed - occupied)`；仅补缺部分计入本项目成本，超额采购余量自动转入公用库存并按加权均价更新单价；
  - `已完成`：缺件全部补齐后可完工，记录收益、计算毛利，支持一键**返单**克隆并按系列折叠汇总成本/毛利趋势；
  - `关闭`（仅进行中可用）：退回全部已占用元件至公用库存并删除项目。
- **总览 / 流水 / 采购 / 备份**：
  - 总览展示库存总值、三档状态下钻、预警/缺货元件清单、按需加载 ECharts 图表（出入库趋势、类别分布、品类库存、月度成本盈利曲线）与 TOP10 榜单；
  - 流水支持按元件与类型服务端筛选和分页；
  - 备份支持一键导出/恢复 JSON（恢复前自动留底，兼容旧版 v1 备份格式）。

## 运行方式

### 方式一：单二进制直接运行（推荐）

先构建前端（嵌入至 `internal/web/dist/`），再编译单二进制：

```bash
cd web && npm ci && npm run build && cd ..
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bom-stock ./cmd/bom-stock
DATA_DIR=./data LISTEN_ADDR=:8080 ./bom-stock
```

支持环境变量或命令行参数：
- `LISTEN_ADDR` / `-addr`：监听地址（默认 `:8080`）
- `DATA_DIR` / `-data-dir`：SQLite 数据目录（默认 `./data`）
- `-healthcheck`：内置健康检查子命令（检查 `/api/health`，退出码 0/1）

Linux 服务器部署可直接参考 [deploy/bom-stock.service](deploy/bom-stock.service) 使用 `systemd` 托管。

### 方式二：Docker（可选）

```bash
docker compose up -d --build
```

数据保存在宿主机 `./data/` 目录。

## 目录结构

```
cmd/bom-stock/    Go 服务入口（含内置 -healthcheck 与优雅退出）
internal/
  api/            HTTP JSON 路由与错误处理
  bom/            立创 .xlsx / .csv BOM 解析器
  db/             SQLite WAL 连接、版本迁移与备份恢复
  matching/       单位归一化、封装兼容与优先级匹配引擎
  service/        核心库存与项目成本账本业务逻辑
  web/            go:embed 静态资源托管（构建产物位于 internal/web/dist/）
web/              Vue 3 + TypeScript + Vite 前端源码
deploy/           systemd 服务单元模板
```

## 开源协议

[MIT](./LICENSE) © 2026 Everaine
