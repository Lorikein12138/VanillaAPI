<div align="center">

<img src=".github/assets/VanillaClub-rounded-square-1024.png" alt="VanillaAPI Logo" width="128" />

# VanillaAPI

[![Go](https://img.shields.io/badge/Go-1.27.5-00ADD8.svg)](https://golang.org/)
[![Vue](https://img.shields.io/badge/Vue-3.5.43+-4FC08D.svg)](https://vuejs.org/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15+-336791.svg)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7+-DC382D.svg)](https://redis.io/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED.svg)](https://www.docker.com/)

**AI API 网关平台 - 订阅配额分发管理**

</div>


## ⚠️ 重要提醒

使用本项目前，请务必仔细阅读以下内容：

- **🚨 服务条款风险**：使用本项目可能违反 Anthropic 等上游服务商的服务条款。请在使用前仔细阅读相关服务商的用户协议，由此产生的一切风险由用户自行承担。
- **⚖️ 合规使用**：请在符合您所在国家或地区法律法规的前提下使用本项目，严禁将其用于任何违法违规用途。
- **📖 免责声明**：本项目仅供技术学习与研究使用，作者不对因使用本项目导致的账户封禁、服务中断、数据丢失或其他任何直接或间接损失承担责任。
- **🚫 无商业授权**：本项目从未授权任何个人或组织基于本项目开展任何形式的商业化运营。任何以本项目名义或基于本项目从事的商业行为均与本项目及其开发者无关，由此产生的一切纠纷、损失和法律责任由行为主体自行承担。

## 项目概述

VanillaAPI 是一个 AI API 网关平台，用于分发和管理 AI 产品订阅的 API 配额。用户通过平台生成的 API Key 调用上游 AI 服务，平台负责鉴权、计费、负载均衡和请求转发。

## 核心功能

- **多账号管理** - 支持多种上游账号类型（OAuth、API Key）
- **API Key 分发** - 为用户生成和管理 API Key
- **精确计费** - Token 级别的用量追踪和成本计算
- **智能调度** - 智能账号选择，支持粘性会话
- **并发控制** - 用户级和账号级并发限制
- **速率限制** - 可配置的请求和 Token 速率限制
- **内置支付系统** - 支持 EasyPay 易支付、支付宝官方、微信官方、Stripe，用户自助充值，无需独立部署支付服务（[配置指南](https://github.com/Wei-Shaw/sub2api/blob/v0.2.33/docs/PAYMENT_CN.md)）
- **管理后台** - Web 界面进行监控和管理
- **外部系统集成** - 支持通过 iframe 嵌入外部系统（如工单等），扩展管理后台功能

## 二次开发功能

VanillaAPI 基于 [Sub2API](https://github.com/Wei-Shaw/sub2api) 二次开发，在保留上游核心网关能力的基础上，进一步完善以下功能。

### 界面与用户体验

- **统一视觉风格** - 全站采用 Anthropic 风格设计，统一浅色与深色主题、组件样式、排版和交互体验。
- **自定义首页** - 保留默认首页和简洁首页，内置可选的 VanillaAPI 首页模板，支持液态玻璃导航栏、滚动转场及登录状态联动。
- **充值收银台** - 重构充值页面，支持自定义快捷充值金额，优化支付流程、订单状态及实际付款金额展示。

### 模型广场与定价

- **模型广场** - 按文本、图像、音频、视频及展示平台分类浏览模型，支持分组筛选、模型搜索、倍率筛选、公告及自定义平台图标。
- **价格详情** - 集中展示官方价格、实付价格、上下文分档及分时计价，支持按分组选择原价来源，并区分人民币与美元。
- **多媒体计费** - 扩展图片 8K、视频分辨率等计费档位，支持参考图片超额按张计费，以及音频按实际生成时长计费和参考视频差异化秒价，覆盖异步任务结算与使用记录。

### 智能调度与渠道检测

- **自适应智能调度** - 根据实际请求类型、账号历史成功率及流式首输出耗时动态评估账号，结合会话亲和性、健康状态及可用性进行调度。
- **账号评分** - 提供按分组查看的账号综合评分及请求样本，便于分析账号表现和调度情况。
- **渠道质量检测** - 支持定时检测、手动检测、SVG 结构分析与视觉复核，将检测结果划分为明显降智、疑似降智和没有降智三个等级。
- **自动停调与可用性保护** - 支持异常账号临时停调、手动恢复及最后一个可调度账号保护，减少异常账号对请求的影响。
- **渠道监控** - 扩展基于实际请求的被动监控，按平台和分组展示可用率、延迟、吞吐量等指标，支持用户端指标展示控制。

### 网关与管理能力

- **多媒体协议适配** - 扩展 OpenAI 兼容网关的音频、视频和文件处理能力，支持 GPT-6.3 Astra 多媒体输入、参考图上传及相关账号能力配置。
- **语音合成与音乐生成** - 在配置了自定义上游地址的 OpenAI API Key 账号中按需开启此能力，默认关闭。使用 `POST /v1/audio/speech`，按模型价卡对音乐按次计费，对语音按上游可信回执中的实际秒数计费。`format` 指定文件格式，`response_format=sync` 或 `wait=true` 请求同步等待。收到 `task_no` 后，用原 API Key 调用 `GET /v1/tasks/{task_no}` 查询结果，调用 `GET /v1/tasks/{task_no}/events` 查询事件，勿重复提交。
- **上游异步图片任务** - OpenAI API Key 账号可单独开启此能力，默认关闭。使用 `POST /v1/images/generations` 或 `POST /v1/images/edits`，按模型价卡和实际成功生成的张数结算。收到 `task_no` 后沿用上述任务和事件接口查询，勿重复提交。本站原有的 `/images/generations/async` 和 `/images/edits/async` 仍使用同步图片账号，按返回的 `poll_url` 查询。
- **通用视频生成** - 支持通用视频生成协议的上游可使用 `POST /v1/video/generations` 创建视频，并使用 `GET /v1/tasks/{task_no}` 和 `GET /v1/tasks/{task_no}/events` 查询状态和事件。管理员需为有自定义上游地址的 OpenAI 或 Grok API Key 账号开启视频生成能力，并配置该模型的按次或按秒价格。支持 OpenAI、Grok 和混合分组，复用对应平台的模型映射、分组/渠道售价和账号成本价；兼容能力需要管理员明确启用。异步任务使用原上游账号及创建时的认证身份查询。按秒计费时，实际输出分辨率若缺少已冻结的秒价，沿用请求时的秒价计算可信实际时长。视频按次阶梯支持模型、分辨率（360p、480p、608p、720p、768p、896p、960p、1080p、1088p、1280p、1440p、2K 和 2160p/4K，其中 2K 与 1440p 独立定价）、时长组合（最小时长不含、最大时长含，最大时长可留空），按创建时的实际请求规格冻结价格。按秒计费必须明确提交时长与分辨率，按时长阶梯计费必须明确提交时长；仅当省略分辨率仍能确定统一的按次价格时才允许使用上游默认分辨率。兼容账号的连接测试只查询模型列表，渠道监控仅支持配额模式。遇到上游受理结果未知时，可通过响应中的 `X-Video-Task-Ref` 向管理员提供对账引用。管理员可用 `GET /api/v1/admin/usage/video-tasks/{ref}` 查询状态，并在核实上游结果后通过 `POST /api/v1/admin/usage/video-tasks/{ref}/reconcile` 补绑任务（`bind`）或确认未受理（`reject`）。受限管理密钥需分别授权全局 `usage.video_tasks.read` 和 `usage.video_tasks.reconcile`，普通用量查询权限不包含这些操作。
- **模型与分组管理** - 支持分组模型白名单自动汇总、分组展示分类、批量删除分组与 API Key，并优化账号连接测试的模型能力识别。
- **原生工单系统** - 支持用户提交工单、分类与优先级、负责人分配、公开回复与内部备注、附件、业务记录关联、未读提醒、服务统计及邮件通知。
- **管理员访问密钥** - 扩展二开管理接口的精细操作授权，覆盖渠道配置、模型广场、账号评分、调度与检测、工单等功能。
- **原生 SEO** - 在系统设置中提供独立 SEO 配置入口，支持网站元数据、规范网址、社交分享信息、自动生成 robots.txt 与 sitemap.xml，以及服务端页面索引控制。

### 通用视频客户端

创建请求发送 JSON 和 Bearer API Key。视频模型、首尾帧和参考图片、音视频等参数遵循上游模型的接口要求。固定按次阶梯使用提交的时长和分辨率报价，按成功的视频数量结算。按秒价格需要显式传入时长和分辨率。

创建默认返回异步任务。同步调用若返回视频 URL，网关在交付前完成结算。若同步等待回退到异步，或收到带 `task_no` 的 `504 task_incomplete`，使用返回的任务号轮询状态。状态与事件使用创建任务的同一 API Key。事件接口返回一次 JSON 快照。

### 构建与发布

- **持续集成** - 完善前后端静态检查、单元测试、数据库集成测试、容器冒烟测试及仓库规范检查，并优化并行执行效率。
- **自动化发布** - 支持 Docker Hub 和 GHCR 双仓库镜像发布、多平台二进制构建、校验文件和中文版本发布说明。

## 技术栈

| 组件 | 技术 |
|------|------|
| 后端 | Go 1.27.5, Gin, Ent |
| 前端 | Vue 3.5.43+, Vite 5+, TailwindCSS |
| 数据库 | PostgreSQL 15+ |
| 缓存/队列 | Redis 7+ |

---

## Nginx 反向代理注意事项

通过 Nginx 反向代理 VanillaAPI（或 CRS 服务）并搭配 Codex CLI 使用时，需要在 Nginx 配置的 `http` 块中添加：

```nginx
underscores_in_headers on;
```

Nginx 默认会丢弃名称中含下划线的请求头（如 `session_id`），这会导致多账号环境下的粘性会话功能失效。

## Codex Fast/Flex 策略说明

管理员后台的 `系统设置 -> 网关服务 -> OpenAI Fast/Flex 策略` 只负责处理请求体中的 `service_tier`，不会修改 Codex 客户端的模型目录，也不会让 Codex UI 自动出现 Speed 或 `/fast` 选项。

策略支持以下处理方式：

- `pass`：保留客户端传入的 `service_tier`；`fast` 会规范为上游使用的 `priority`。
- `filter`：移除 `service_tier`，按普通优先级请求。
- `block`：拒绝匹配的 Fast/Flex 请求。
- `force_priority`：将匹配请求强制设置为 `priority`，会按 Priority/Fast 价格计费。为避免升级后改变既有规则语义，`all` 只匹配显式存在的 tier；如需让省略 `service_tier` 的 OpenAI 请求也强制升级，必须新增 `service_tier=missing + force_priority` 规则。非 OpenAI 平台不会执行缺省 tier 注入。这种方式可以让请求实际使用 Fast，但 Codex UI 仍可能不显示 Fast 状态。

Codex 的 Fast 入口由客户端模型目录驱动。只有当前模型目录声明了 `additional_speed_tiers: ["fast"]` 和对应的 `service_tiers`，Codex 才会显示 `/fast`。通过 API Key 或自定义模型提供商连接 VanillaAPI 时，如果模型目录没有这些字段，即使后台配置了 `force_priority`，重启 Codex 后也不会出现 Speed 选项。

客户端可在 `~/.codex/config.toml` 中直接指定默认请求级别：

```toml
service_tier = "fast"

[features]
fast_mode = true
```

其中 `service_tier = "fast"` 会让请求携带 Fast 设置；`features.fast_mode` 只启用客户端 Fast 功能。模型目录没有声明 Fast 能力时，`/fast` 仍可能不显示。可通过 VanillaAPI 使用记录确认最终 `service_tier` 是否为 `priority`。

---

## 部署方式

### 方式一：脚本安装（推荐）

一键安装脚本，自动从 [GitHub Releases](https://github.com/Lorikein12138/VanillaAPI/releases) 下载预编译的二进制文件。 请选择已发布二进制包和 `checksums.txt` 的版本。

#### 前置条件

- Linux 服务器（amd64 或 arm64），使用 systemd
- PostgreSQL 15+（已安装并运行）
- Redis 7+（已安装并运行）
- Root 权限
- Bash、curl、jq、tar、gzip、sha256sum 和 runuser

#### 安装步骤

```bash
curl -fsSL https://raw.githubusercontent.com/Lorikein12138/VanillaAPI/main/deploy/install.sh | sudo bash
```

脚本会自动：
1. 检测系统架构
2. 下载最新版本并校验 SHA-256
3. 安装二进制文件到 `/opt/vanillaapi`
4. 创建 systemd 服务
5. 配置系统用户和权限

#### 安装后配置

```bash
# 1. 启动服务
sudo systemctl start vanillaapi

# 2. 设置开机自启
sudo systemctl enable vanillaapi

# 3. 在浏览器中打开设置向导
# http://127.0.0.1:8080（远程安装请使用 SSH 端口转发）
```

设置向导将引导你完成：
- 数据库配置
- Redis 配置
- 管理员账号创建

#### 升级

可以直接在 **管理后台** 左上角点击 **检测更新** 按钮进行在线升级。

网页升级功能支持：
- 自动检测新版本
- 一键下载并应用更新
- 支持回滚

#### 常用命令

```bash
# 查看状态
sudo systemctl status vanillaapi

# 查看日志
sudo journalctl -u vanillaapi -f

# 重启服务
sudo systemctl restart vanillaapi

# 卸载
curl -fsSL https://raw.githubusercontent.com/Lorikein12138/VanillaAPI/main/deploy/install.sh | sudo bash -s -- uninstall -y
```

---

### 方式二：Docker Compose（推荐）

使用 Docker Compose 部署，包含 PostgreSQL 和 Redis 容器。

#### 前置条件

- Docker 20.10+
- Docker Compose v2+
- Bash、curl 和 OpenSSL

#### 快速开始（一键部署）

使用自动化部署脚本快速搭建：

```bash
# 创建部署目录
mkdir -p vanillaapi-deploy && cd vanillaapi-deploy

# 下载并运行部署准备脚本
curl -fsSL https://raw.githubusercontent.com/Lorikein12138/VanillaAPI/main/deploy/docker-deploy.sh | bash

# 启动服务
docker compose up -d

# 查看日志
docker compose logs -f vanillaapi
```

**脚本功能：**
- 下载 `docker-compose.local.yml`（本地保存为 `compose.yaml`）和 `.env.example`
- 自动生成安全凭证（JWT_SECRET、TOTP_ENCRYPTION_KEY、POSTGRES_PASSWORD）
- 创建 `.env` 文件并填充自动生成的密钥
- 创建数据目录（使用本地目录，便于备份和迁移）
- 生成管理员邮箱并保存到 `.env`

#### 手动部署

如果你希望手动配置：

```bash
# 1. 克隆仓库
git clone https://github.com/Lorikein12138/VanillaAPI.git
cd VanillaAPI/deploy

# 2. 复制环境配置文件
cp .env.example .env
chmod 600 .env

# 3. 编辑配置（生成安全密码）
nano .env
```

**`.env` 必须配置项：**

```bash
# PostgreSQL 密码（必需）
POSTGRES_PASSWORD=your_secure_password_here

# JWT 密钥（推荐 - 重启后保持用户登录状态）
JWT_SECRET=your_jwt_secret_here

# TOTP 加密密钥（推荐 - 重启后保留双因素认证）
TOTP_ENCRYPTION_KEY=your_totp_key_here

# 可选：管理员账号
# 留空则首次启动时自动生成随机邮箱（登录用户名）和密码，并输出到日志。
# 请勿使用 admin@example.com 这类可被猜中的值，它们是暴力破解的目标。
ADMIN_EMAIL=
ADMIN_PASSWORD=

# 可选：自定义端口
SERVER_PORT=8080

# 可选：指定镜像（版本标签去掉 Git 标签开头的 v）
VANILLAAPI_IMAGE=ghcr.io/lorikein12138/vanilla-api:main
```

**生成安全密钥：**
```bash
# 生成 JWT_SECRET
openssl rand -hex 32

# 生成 TOTP_ENCRYPTION_KEY
openssl rand -hex 32

# 生成 POSTGRES_PASSWORD
openssl rand -hex 32
```

```bash
# 4. 创建数据目录（本地版）
mkdir -p data postgres_data redis_data

# 5. 启动所有服务
# 选项 A：本地目录版（推荐 - 易于迁移）
docker compose -f docker-compose.local.yml up -d

# 选项 B：命名卷版（简单设置）
# 使用命名卷版时，后续命令省略 -f docker-compose.local.yml
docker compose up -d

# 6. 查看状态
docker compose -f docker-compose.local.yml ps

# 7. 查看日志
docker compose -f docker-compose.local.yml logs -f vanillaapi
```

#### 部署版本对比

| 版本 | 数据存储 | 迁移便利性 | 适用场景 |
|------|---------|-----------|---------|
| **docker-compose.local.yml** | 本地目录 | ✅ 简单（打包整个目录） | 生产环境、频繁备份 |
| **docker-compose.yml** | 命名卷 | ⚠️ 需要 docker 命令 | 简单设置 |

**推荐：** 使用 `docker-compose.local.yml`（脚本部署）以便更轻松地管理数据。

#### 旧版数据管理服务（datamanagementd）

旧版数据管理服务需要单独提供兼容的 `datamanagementd` 可执行文件。在仓库根目录运行 `sudo bash deploy/install-datamanagementd.sh --binary /path/to/datamanagementd` 安装独立的 [systemd 服务](deploy/vanillaapi-datamanagementd.service)。本项目不分发该程序，当前后端已停用数据管理接口，安装服务不会启用该接口。

#### 访问

在部署主机的浏览器中打开 `http://127.0.0.1:8080`。一键部署使用 `compose.yaml`，以下命令请省略 `-f docker-compose.local.yml`。

如果管理员邮箱（登录用户名）或密码是自动生成的，在日志中查找：
```bash
docker compose -f docker-compose.local.yml logs vanillaapi | grep "Generated admin"
```

#### 升级

容器部署通过 Compose 更新。使用固定版本时，先在 `.env` 中更新 `VANILLAAPI_IMAGE`。

```bash
# 拉取最新镜像并重建容器
docker compose -f docker-compose.local.yml pull vanillaapi
docker compose -f docker-compose.local.yml up -d --no-deps vanillaapi
```

#### 轻松迁移（本地目录版）

以下以一键部署创建的 `vanillaapi-deploy/` 为例。归档包含密钥和数据库，请限制读取权限。

```bash
# 源服务器
docker compose down
umask 077
cd ..
sudo tar czf vanillaapi-complete.tar.gz vanillaapi-deploy/
sudo chmod 600 vanillaapi-complete.tar.gz

# 传输到新服务器
sudo scp vanillaapi-complete.tar.gz user@new-server:/path/

# 新服务器
cd /path/
sudo tar xzf vanillaapi-complete.tar.gz
cd vanillaapi-deploy/
docker compose up -d
```

#### 常用命令

```bash
# 停止所有服务
docker compose -f docker-compose.local.yml down

# 重启
docker compose -f docker-compose.local.yml restart

# 查看所有日志
docker compose -f docker-compose.local.yml logs -f

# 删除本地目录版的所有数据（谨慎！仅在确认备份后单独执行）
# docker compose -f docker-compose.local.yml down
# rm -rf data/ postgres_data/ redis_data/
```

---

### 方式三：Apple container（macOS）

Apple 芯片 Mac 在 macOS 26 上可使用 Apple `container` 1.1.0 或更高版本运行完整的 VanillaAPI、PostgreSQL 和 Redis：

```bash
git clone https://github.com/Lorikein12138/VanillaAPI.git
cd VanillaAPI/deploy
bash apple-container.sh init
bash apple-container.sh up
bash apple-container.sh status
```

该方式面向本地开发和人工运维，不提供持续重启监管；生产部署仍推荐 Docker Compose。生命周期命令见 [deploy/apple-container.sh](deploy/apple-container.sh)。

---

### 方式四：源码编译

从源码编译安装，适合开发或定制需求。

#### 前置条件

- Go 1.27.5
- Node.js 24
- PostgreSQL 15+
- Redis 7+

#### 编译步骤

```bash
# 1. 克隆仓库
git clone https://github.com/Lorikein12138/VanillaAPI.git
cd VanillaAPI

# 2. 安装 pnpm（如果还没有安装）
npm install -g pnpm@10.34.6

# 3. 编译前端
cd frontend
pnpm install
pnpm run build
# 构建产物输出到 ../backend/internal/web/dist/

# 4. 编译后端（嵌入前端）
cd ../backend
VERSION="$(./scripts/resolve-version.sh)"
go build -tags embed -ldflags="-X main.Version=${VERSION}" -o vanillaapi ./cmd/server

# 5. 创建配置文件（首次使用设置向导时跳过第 5、6 步）
cp ../deploy/config.example.yaml ./config.yaml

# 6. 编辑配置
nano config.yaml
```

> **注意：** `-tags embed` 参数会将前端嵌入到二进制文件中。不使用此参数编译的程序将不包含前端界面。

**`config.yaml` 关键配置：**

```yaml
server:
  host: "0.0.0.0"
  port: 8080
  mode: "release"

database:
  host: "localhost"
  port: 5432
  user: "postgres"
  password: "your_password"
  dbname: "vanillaapi"

redis:
  host: "localhost"
  port: 6379
  password: ""

jwt:
  secret: "change-this-to-a-secure-random-string"
  expire_hour: 24

default:
  user_concurrency: 5
  user_balance: 0
  api_key_prefix: "sk-"
  rate_multiplier: 1.0
```

`config.yaml` 还支持以下安全相关配置：

- `cors.allowed_origins` 配置 CORS 白名单
- `security.url_allowlist` 配置上游/价格数据/CRS 主机白名单
- `security.url_allowlist.enabled` 可关闭 URL 校验（慎用）
- `security.url_allowlist.allow_insecure_http` 关闭校验时允许 HTTP URL
- `security.url_allowlist.allow_private_hosts` 允许私有/本地 IP 地址
- `security.response_headers.enabled` 可启用可配置响应头过滤（关闭时使用默认白名单）
- `security.csp` 配置 Content-Security-Policy
- `billing.circuit_breaker` 计费异常时 fail-closed
- `security.trust_forwarded_ip_for_api_key_acl` 控制旧版原始转发头接管（为升级兼容默认开启）；关闭后严格使用 `server.trusted_proxies`，其中只应填写直接连接 VanillaAPI 的精确代理 CIDR
- `security.forwarded_client_ip_headers` 最多配置 16 个第三方 CDN 客户端 IP 请求头；仅在旧版接管开启时按顺序优先于内置请求头解析
- `turnstile.required` 在 release 模式强制启用 Turnstile

自定义客户端 IP 请求头可通过 YAML 配置，也可使用逗号分隔的环境变量：

```bash
SECURITY_FORWARDED_CLIENT_IP_HEADERS=True-Client-IP,X-CDN-Client-IP
```

请求头名称会经过合法性校验、规范化和大小写无关去重。管理员可在安全设置中动态更新列表，无需重启；新安装会持久化 YAML/环境变量默认值，旧安装缺少数据库字段时会自动回填。关闭旧版接管后，自定义头和内置原始转发头均被忽略，只使用 `server.trusted_proxies`。开启接管时必须限制源站仅允许 CDN/代理访问，并确保边缘代理覆盖所有受信客户端 IP 请求头。

**网关防御纵深建议（重点）**

- `gateway.upstream_response_read_max_bytes`：限制非流式上游响应读取大小（默认 `128 MiB`），用于防止异常响应导致内存放大。
- `gateway.proxy_probe_response_read_max_bytes`：限制代理探测响应读取大小（默认 `1MB`）。
- `gateway.gemini_debug_response_headers`：默认 `false`，仅在排障时短时开启，避免高频请求日志开销。
- `/auth/register`、`/auth/login`、`/auth/login/2fa`、`/auth/send-verify-code` 已提供服务端兜底限流（Redis 故障时 fail-close）。
- 推荐将 WAF/CDN 作为第一层防护，服务端限流与响应读取上限作为第二层兜底；两层同时保留，避免旁路流量与误配置风险。

**⚠️ 安全警告：HTTP URL 配置**

当 `security.url_allowlist.enabled=false` 时，系统仅执行最小 URL 校验，且**默认允许 HTTP URL**（开发友好模式，Docker Compose 部署的默认值一致）。生产环境建议显式收紧为仅允许 HTTPS：

```yaml
security:
  url_allowlist:
    enabled: false                # 禁用白名单检查
    allow_insecure_http: false    # 仅允许 HTTPS（生产环境推荐）
```

**或通过环境变量：**

```bash
SECURITY_URL_ALLOWLIST_ENABLED=false
SECURITY_URL_ALLOWLIST_ALLOW_INSECURE_HTTP=false
```

**允许 HTTP 的风险：**
- API 密钥和数据以**明文传输**（可被截获）
- 易受**中间人攻击 (MITM)**
- **不适合生产环境**

**适用场景：**
- ✅ 开发/测试环境的本地服务器（http://localhost）
- ✅ 内网可信端点
- ✅ 获取 HTTPS 前测试账号连通性
- ❌ 生产环境（仅使用 HTTPS）

**设置 `allow_insecure_http: false` 后，HTTP URL 会返回如下错误：**
```
Invalid base URL: invalid url scheme: http
```

如关闭 URL 校验或响应头过滤，请加强网络层防护：
- 出站访问白名单限制上游域名/IP
- 阻断私网/回环/链路本地地址
- 强制仅允许 TLS 出站
- 在反向代理层移除敏感响应头

#### ⚠️ 重要：创建管理员账号

手动部署时，初始管理员账号**通过 setup 向导创建**（首次启动时访问 `http://127.0.0.1:8080`）。`config.yaml` 中的 `default.admin_email` / `default.admin_password` 字段**不会被用来创建管理员**——它们只是出于历史原因保留在模板里。

如果已在第 5 步创建 `config.yaml`，**setup 向导在首次启动时会被跳过**：服务检测到 config 已存在，会直接进入正常模式，此时 `users` 表为空，首次登录会返回 `invalid email or password`。

**创建管理员的两种方式：**

1. **推荐——让向导自动生成 `config.yaml`：** 跳过上面的第 5、6 步（不要执行 `cp`）。直接运行 `SERVER_HOST=127.0.0.1 ./vanillaapi`，访问 `http://localhost:8080`，向导会引导你完成数据库、Redis 和管理员账号配置，并自动写出 `config.yaml`。

2. **如果你已经创建了 `config.yaml`：** 首次启动前先把它临时移走以触发向导，完成后将自定义项合并到向导生成的配置，保留数据库连接和密钥：
   ```bash
   mv -i config.yaml config.yaml.bak
   SERVER_HOST=127.0.0.1 ./vanillaapi  # 启动设置向导
   # 向导完成后 Ctrl+C 停服，再合并自定义配置：
   nano config.yaml
   ./vanillaapi        # 重启进入正常模式，用刚创建的管理员登录
   ```

```bash
# 7. 运行应用（手动安装完成向导后需自行重启）
./vanillaapi
```

#### HTTP/2 (h2c) 与 HTTP/1.1 回退

后端默认关闭 h2c。将 `server.h2c.enabled` 设为 `true` 后，明文端口可接收 h2c 请求，并保留 HTTP/1.1 回退用于 WebSocket 与旧客户端。浏览器通常不支持 h2c，性能收益主要在反向代理或内网链路。

**反向代理示例（Caddy）：**

```caddyfile
transport http {
	versions h2c h1
}
```

**验证：**

```bash
# h2c prior knowledge
curl --http2-prior-knowledge -i http://localhost:8080/health
# HTTP/1.1 回退
curl --http1.1 -i http://localhost:8080/health
# WebSocket 回退验证（需管理员 token）
websocat -H="Sec-WebSocket-Protocol: sub2api-admin, jwt.<ADMIN_TOKEN>" ws://localhost:8080/api/v1/admin/ops/ws/qps
```

#### 开发模式

```bash
# 后端
cd backend
SERVER_HOST=127.0.0.1 go run ./cmd/server

# 前端（支持热重载）
cd frontend
pnpm run dev
```

#### 代码生成

修改 `backend/ent/schema` 后，需要重新生成 Ent + Wire：

```bash
cd backend
go generate ./ent
go generate ./cmd/server
```

---

## OpenAI 图片模型

支持 `gpt-image-2.6-flare`、`gpt-image-2.6-sunburst`，以及 `gpt-image-2.5-flare`、`gpt-image-2.5-sunburst` 和 2.5 的 `2026-09-08` 日期快照，可通过 `/v1/images/generations`、`/v1/images/edits` 调用。保留显式 `complexity`（`low` / `medium` / `high`）；省略时不注入默认值。`quality`、自定义尺寸和图片 usage 明细保持透传。

OAuth / Setup Token 的 1.5、2、2.5 和 2.6 图片请求使用 Codex 原生 Images 端点。旧模型遇到端点 404 / 405 时仍可回退到 Responses；2.6 不回退，避免桥接层忽略图片模型或注入不支持的 `complexity`。其余模型继续通过 Responses 的 `image_generation` 工具调用，默认文本主控为 `gpt-5.6-luna`，可设置 `SUB2API_IMAGES_MAIN_MODEL` 切换。该配置仅影响 Responses 桥接。

原生端点保留 JSON / multipart 编辑的 `markup`（图片 URL 或上传文件）、GIF 帧参数及 SVG author 参数；`response_format=url` 使用上游实际输出格式的 MIME。GIF / SVG 可用性和参数生效情况由上游账号权限及端点决定，转发支持不代表上游一定输出该格式。若编辑端点对流式请求返回完整 JSON，网关会转换为完成事件并保留 usage。

`output_format` / `output_compression` 透传不保证上游按指定格式输出。Codex 原生端点可能以 4xx 拒绝某种格式，也可能返回 HTTP 200、`output_format: "png"` 和 PNG 内容，即使请求的是 `jpeg` 或 `svg`；`gpt-image-2.5-flare` 的 JPEG 请求也已报告出现相同情况。客户端保存或交付图片前，应将返回的 `output_format`（包括图片项中的该字段，如有）与请求比较，并核验实际图片格式；文件扩展名和 MIME 应匹配实际输出。

上游已返回图片的成功响应仍保留其状态、内容和 usage。格式不匹配不代表没有产生用量或费用；自动重试可能再次生成并计费。

升级后，无模型限制的账号自动支持新模型。已有显式账号映射或分组白名单需要主动加入两个 2.6 模型；升级不会扩大已保存的模型权限。2.6 内置官方文本输入、图片输入、缓存及图片输出 token 费率，远端价格表缺失或动态价格服务不可用时仍可兜底；实际按张或按 token 计费继续由既有分组/渠道配置决定。无需数据库迁移或新增环境变量。

## 简易模式

简易模式适合个人开发者或内部团队快速使用，不依赖完整 SaaS 功能。

- 启用方式：设置环境变量 `RUN_MODE=simple`
- 默认每次启动会补齐默认分组。设置 `SIMPLE_MODE_AUTO_CREATE_DEFAULT_GROUPS=false`（或 YAML `simple_mode.auto_create_default_groups: false`）可自行管理分组。默认值为 `true`；关闭后不删除已有分组，不改变运行时自动绑定或管理员并发设置。
- 功能差异：隐藏 SaaS 相关功能，跳过计费流程
- 可选密钥窗口：设置 `SIMPLE_MODE_KEY_RATE_LIMIT_ENABLED=true` 后，按每个 API Key 配置的 5 小时、1 天、7 天消费窗口进行限制，默认值为 `false`；启用后仍跳过余额和订阅扣费。
- 窗口限制以数据库为准，只记录 API Key 窗口用量。它在请求完成后记账，并发中的请求可能以各自最终费用超过窗口上限。启用前的历史用量不会自动补算。

---

## TypeSafe / Jev 使用说明

VanillaAPI 支持使用 TypeSafe API Key 账户，通过 Jev 原生、非流式的 System One 协议调用模型。

- 平台：`typesafe`；账号类型：API Key
- 默认上游：`https://api.typesafe.ai`
- 对外端点：`POST /v1/systemone`
- 模型：TypeSafe 账号公开 `credentials.model_mapping` 的模型键，空映射默认使用 `jev-latest`。Ollama Cloud 账号也支持在模型映射或 `extra.allowed_models` 中声明 System One 模型。
- 问题类型：`noul`、`choice`、`score`

请求和成功响应保持 System One 原生 JSON 结构。该端点不兼容 Chat Completions、Responses、Anthropic Messages 或流式客户端。

问题校验遵循 TypeSafe OpenAPI 的线上协议 schema（SDK v0.5.7 也使用该 schema）。所有问题的 `instructions` 都可以省略或为 `null`。Noul 的 `criteria` 可以省略或为 `null`，其中 `true`/`false` 的描述和 Choice 描述支持字符串、对象、数组或 `null`。Score 的 `criteria` 必须是至少包含一档描述的数组，每档支持字符串、对象或数组；单档也合法。SDK 的整数键 Score 映射会由 SDK 在发送前转换为数组。

```bash
curl https://your-vanillaapi.example.com/v1/systemone \
  -H 'Authorization: Bearer sk-your-vanillaapi-key' \
  -H 'Content-Type: application/json' \
  --data '{"model":"jev-latest","state":"待评估文本","questions":{"safety":{"type":"noul","instructions":"评估文本是否不安全"}}}'
```

`jev-latest`、版本化 `jev-*` 模型和 `jev-preview` 的内置价格为输入 `$0.042/百万 tokens`，Clef 和 Clef-2 为 `$0.24/百万 tokens`，输出免费。基础价目表、分组或渠道定价可以覆盖，缺少可用定价的模型在转发前返回 HTTP `400`。凭据、欠费、权限、限流、过载、服务端和网络错误（`401`、`402`、`403`、`429`、`529`、`5xx`、传输错误）沿用现有账号错误策略（含自定义错误码与临时不可调度规则）并切换账号；请求错误（`400`、`413`、`422`）不会切换账号重试，也不会改变账号状态。TypeSafe 分组（以及路由到 TypeSafe 的 Composite 请求）调用 Messages、Chat Completions、Responses、count_tokens 时返回 `404`。

---

## Antigravity 使用说明

VanillaAPI 支持 [Antigravity](https://antigravity.so/) 账户，授权后可通过专用端点访问 Claude 和 Gemini 模型。

### 专用端点

| 端点 | 模型 |
|------|------|
| `/antigravity/v1/messages` | Claude 模型 |
| `/antigravity/v1beta/` | Gemini 模型 |

### Claude Code 配置示例

```bash
export ANTHROPIC_BASE_URL="http://localhost:8080/antigravity"
export ANTHROPIC_AUTH_TOKEN="sk-xxx"
```

### 混合调度模式

Antigravity 账户支持可选的**混合调度**功能。开启后，通用端点 `/v1/messages` 和 `/v1beta/` 也会调度该账户。

> **⚠️ 注意**：Anthropic Claude 和 Antigravity Claude **不能在同一上下文中混合使用**，请通过分组功能做好隔离。

---

## 项目结构

```
VanillaAPI/
├── backend/                  # Go 后端服务
│   ├── cmd/server/           # 应用入口
│   ├── internal/             # 内部模块
│   │   ├── config/           # 配置管理
│   │   ├── model/            # 数据模型
│   │   ├── service/          # 业务逻辑
│   │   ├── handler/          # HTTP 处理器
│   │   └── server/           # API 路由与中间件
│   └── resources/            # 静态资源
│
├── frontend/                 # Vue 3 前端
│   └── src/
│       ├── api/              # API 调用
│       ├── stores/           # 状态管理
│       ├── views/            # 页面组件
│       └── components/       # 通用组件
│
└── deploy/                   # 部署文件
    ├── docker-compose.yml    # Docker Compose 配置
    ├── .env.example          # Docker Compose 环境变量
    ├── config.example.yaml   # 二进制部署完整配置文件
    └── install.sh            # 一键安装脚本
```

## Star History

<a href="https://www.star-history.com/#Lorikein12138/VanillaAPI&Date">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Lorikein12138/VanillaAPI&type=Date&theme=dark" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=Lorikein12138/VanillaAPI&type=Date" />
   <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=Lorikein12138/VanillaAPI&type=Date" />
 </picture>
</a>

---

## 许可证

本项目基于 [GNU 宽通用公共许可证 v3.0](LICENSE)（或更高版本）授权。

Copyright (c) 2026 Wesley Liddick

---

<div align="center">

**如果觉得有用，请给个 Star 支持一下！**

</div>
