# HANDOVER

## 项目

元件仓（bom-stock）：FastAPI + 原生前端 + SQLite，Docker 部署。仓库
`http://8.146.238.150:10200/everaine/bom-stock.git`。

## 运行

- 本地：`docker compose up -d --build`，浏览器 `http://127.0.0.1:8080`。
- 直跑 Python：`DATA_DIR=data python -m uvicorn app.main:app --host 0.0.0.0 --port 8080`（需先装 requirements）。
- 数据：容器内 `/data/bom_stock.db`，宿主 `./data`。
- 环境变量：模板 `.env.example`；`.env` 与 `certs/` 均被 .gitignore 忽略。

## 部署（debian）

- 主机：debian（10.10.10.11），目录 `/srv/stacks/bomstock`，容器名 `bom-stock`，
  宿主端口 `9402`，对外 `http://8.146.238.150:10402`（frps 转发）。
- 数据：`/srv/stacks/bomstock/data`（root 所有，写入前先备份）。
- 2026-11-20 之前是「本地构建镜像 → docker save / load」的方式；本次改为在
  `/srv/stacks/bomstock` 拉取 Git 仓库后 `sudo docker compose up -d --build`。
- 更新步骤：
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
  sudo docker tag bom-stock:rollback-<时间> bom-stock:latest
  sudo docker compose up -d
  ```
  compose 文件 / `.env` 改动回滚用同目录下带时间戳的备份。

## OIDC（frpc service hub）

- Hub：`https://8.146.238.150:9083`，OIDC client_id `bom-stock`，名称「元件仓」。
- 已登记回调：
  - `http://8.146.238.150:10402/auth/callback`
  - `http://10.10.10.11:9402/auth/callback`
- `requires_consent=false`（第一方应用直接 SSO）。
- 客户端密钥只在 debian `/srv/stacks/bomstock/.env` 的 `OIDC_CLIENT_SECRET`；Hub 侧只能重置不能查看。
  如怀疑泄露，在 Hub「应用接入 → 元件仓 → 重置密钥」后同步改 `.env` 并重启。
- Hub 根证书：`/srv/stacks/bomstock/certs/frpc-hub-ca.pem`，容器内挂载为 `/certs`，
  `OIDC_CA_BUNDLE=/certs/frpc-hub-ca.pem`。Hub 证书轮换后需重新下载根证书。
- Hub 侧为支持跨站 SSO 改了两项（备份 `/opt/minedocker/Frpc Service Hub/.env.pre-oidc-20261120-112619`）：
  `OIDC_ISSUER=https://8.146.238.150:9083`、`COOKIE_SAMESITE=lax`，并重建了 app 容器。
- 访问控制：`OIDC_ALLOWED_USERS`、`OIDC_REQUIRED_ROLES` 默认留空 = 任何通过 Hub 认证的账号可访问。
  要收紧就填用户名或角色 key（如 `admin`），改完重启容器。
- 会话：`AUTH_SESSION_SECRET` 随机 64 hex，`AUTH_SESSION_MAX_AGE_SECONDS` 默认 7 天。
  停用 Hub 账号不会立刻踢掉已有元件仓会话，缩短有效期或换 secret 可立即失效。

## 已知坑

- 触屏封装下拉不要用 `<datalist>`：iOS Safari 不弹，部分 Android WebView 也不弹。现在用自绘列表
  （`.combo`），并且选项点击要 `preventDefault()`，否则 label 会把点击转发给输入框把列表重新打开。
- 浏览器访问 Hub 使用内部 CA 证书，客户端需要安装 Hub 根证书（Hub 管理后台可下载
  `.pem/.cer/.mobileconfig`），否则会看到证书警告；服务端信任由 `OIDC_CA_BUNDLE` 解决。
- Hub 的 `OIDC_ISSUER` 固定为对外地址；若以后改域名/端口，需同步改元件仓 `OIDC_ISSUER` 与回调。
- 新增依赖 `PyJWT[crypto]` 与 `cryptography` 已按版本钉住；镜像构建需要能访问 PyPI。

## 进度

- 2026-11-20：封装预设触屏下拉、螺丝类别与预设、OIDC 登录、Hub 应用接入、debian 部署。
- 待确认：除 everaine 外的 Hub 账号是否允许使用元件仓（当前放行全部已认证账号）。

## 录入数据审阅（2026-11-20）

线上 19 种元件、0 个项目。主要问题：11 种元件归在「其他」，其中开关、DC 座、Type-C、排针
应归到「开关 / 连接器」；LED 名称「翠绿」缺少规格；部分封装填「插件 / SMD / 飞达料槽」而非封装；
位置「飞达料槽 / 抽屉03」不符合 `前缀+盒子-槽位` 自动分配格式；高用量 SMD 阈值 10 偏低。
