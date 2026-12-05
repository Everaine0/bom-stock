# HANDOVER

## 项目

元件仓（bom-stock）：FastAPI + 原生前端 + SQLite，Docker 部署。仓库
`https://gitea.local.zleap.fyi/everaine/bom-stock.git`；debian 上以
`http://127.0.0.1:9200/everaine/bom-stock.git` 拉取（同一 Gitea）。

## 运行

- 本地：`docker compose up -d --build`，浏览器 `http://127.0.0.1:8080`。
- 直跑 Python：`DATA_DIR=data python -m uvicorn app.main:app --host 0.0.0.0 --port 8080`（需先装 requirements）。
- 数据：容器内 `/data/bom_stock.db`，宿主 `./data`。
- 无登录：局域网直接访问（2026-12-05 移除 OIDC）。不再需要 `.env`、`certs/`。

## 部署（debian）

- 主机 debian（10.10.10.11），目录 `/srv/stacks/bomstock`，容器 `bom-stock`，
  宿主端口 `9402`，局域网入口 `http://10.10.10.11:9402`。
- 端口由服务器本地 `docker-compose.override.yml` 覆盖（未入库，已写入
  `.git/info/exclude`）。`git pull` 不会带回它，换机器或重装时要重建：

  ```yaml
  services:
    bom-stock:
      ports: !override
        - "9402:8080"
  ```

- 数据：`/srv/stacks/bomstock/data`（root 所有，写入前先备份）。
- 2026-12-05 去 OIDC 部署记录：
  - 代码提交 `e4d0f8c`；镜像 `bom-stock:candidate-oidc-removal` → `bom-stock:latest`，
    image id `e6965bfc2451`（2026-12-05 17:47 构建）。
  - 回滚镜像 `bom-stock:rollback-oidc-20261205-1730`（旧 OIDC 版，`b11d97485cf1`）。
  - 数据库备份 `data/bom_stock.db.pre-oidc-removal-20261205-1730`。
  - 已删除服务器 `.env`（OIDC client secret）与 `certs/`（Hub 内部 CA）。
    旧 compose 备份 `docker-compose.yml.pre-oidc-20261120` 保留。
- 构建坑：Docker Hub 镜像站 `docker.1panel.live` 返回 403；先
  `docker pull registry-1.docker.io/library/python:3.13-slim` 并
  `docker tag ... python:3.13-slim`，再构建：

  ```bash
  docker build --pull=false \
    --build-arg HTTP_PROXY=http://10.10.10.3:7890 \
    --build-arg HTTPS_PROXY=http://10.10.10.3:7890 \
    -t bom-stock:latest .
  ```

  不加代理构建参数时 pip 直连 PyPI 极慢（约 10 KB/s）。
- 以后更新（端口覆盖文件已存在）：

  ```bash
  cd /srv/stacks/bomstock
  sudo docker tag bom-stock:latest bom-stock:rollback-$(date +%Y%m%d-%H%M) || true
  sudo git -c http.proxy= pull --ff-only
  sudo docker compose up -d --build
  curl -fsS http://127.0.0.1:9402/api/health
  ```

- 回滚：

  ```bash
  cd /srv/stacks/bomstock
  sudo docker tag bom-stock:rollback-oidc-20261205-1730 bom-stock:latest
  sudo docker compose up -d
  ```

  回滚到 OIDC 版需恢复 `.env`、`certs/frpc-hub-ca.pem`，并在 Hub 重置 client secret；
  只想回到无 OIDC 的旧版可用 `bom-stock:rollback-20261120-1138`（2026-08-20 构建，功能较旧）。

## OIDC 已移除（2026-12-05）

- 代码：删除 `app/auth.py`；`main.py` 去掉鉴权中间件与 auth 路由；前端去掉登录块与
  401 跳转；`style.css` 去掉 `.auth-*`；`requirements.txt` 去掉 `PyJWT[crypto]`、
  `cryptography`；`.env.example` 删除；compose 去掉 OIDC/AUTH 变量与 `certs` 挂载。
- Hub 侧残留（不影响运行，未改动）：
  - OAuth client `bom-stock`（名称「元件仓」）仍 active，回调仍登记 10402 与
    `http://10.10.10.11:9402/auth/callback`；如不再需要可在 Hub「应用接入」删除。
  - Hub 服务 `service:23`（原件仓）已于 2026-12-02 23:51 被删除，因此公网
    `http://8.146.238.150:10402` 不再通；当前可用入口是局域网 `http://10.10.10.11:9402`。
  - 如需恢复公网入口，需在 Hub 重建服务/端口（remote 10402 → local 10.10.10.11:9402）
    或另配 frpc；这条与本次去 OIDC 无关，之前已断。

## 已知坑

- 触屏封装下拉不要用 `<datalist>`：iOS Safari 不弹，部分 Android WebView 也不弹。现在用自绘
  芯片网格（`.combo`），并且选项点击要 `preventDefault()`，否则 label 会把点击转发给输入框把列表重新打开。
- 桌面端只有点右侧箭头/键盘 ↓ 才展开；触屏（`pointer: coarse`）点输入框也会展开。改完静态文件
  后浏览器可能需要硬刷新，页面没有资源版本号。
- 端口覆盖文件 `docker-compose.override.yml` 不在仓库里；新机器部署必须重建，否则容器会映射到
  8080，frps/反代与文档里的 9402 全部对不上。
- 公网 10402 依赖 Hub 服务记录，记录被删后 frps 不会监听该端口（直连表现为连接拒绝）；
  排查入口应在 Hub「服务」与 gateway `/etc/frp/frpc.toml` 的 hub-managed 段。

## 进度

- 2026-11-20：封装预设触屏下拉、螺丝类别与预设、OIDC 登录、Hub 应用接入、debian 部署完成。
- 2026-12-05：移除 OIDC 并部署 debian。验证：容器 healthy；`/api/health` 200；首页、
  `/api/settings`、`/api/components` 无 Cookie 200；`/auth/login`、`/auth/callback`、
  `/api/auth/me`、`/auth/logout` 均 404；容器环境无 OIDC/AUTH 变量；镜像内无
  `jwt` / `cryptography`；局域网 10.10.10.11:9402 200。线上数据保持 48 种元件、
  57 条流水、0 个项目、库存 21535，与部署前一致。
- 待确认：debian 线上数据是否按「录入数据审阅」修正（分类 / 封装 / 位置 / 阈值）。

## 录入数据审阅（2026-11-20）

- 线上现有 48 种元件、0 个项目（数据库 2026-11-20 14:03 更新）。早期 19 种时的审阅结论仍适用：
  16 种归在「其他」；「翠绿」缺规格；封装列混入「插件 / SMD / 飞达料槽」；位置
  「飞达料槽 / 抽屉03」不符合 `前缀+盒子-槽位` 自动分配格式；高用量 SMD 阈值 10 偏低。
- 当前全局阈值 10、损耗 2%、`slots_per_box=24`；未自动改动，等待确认。
