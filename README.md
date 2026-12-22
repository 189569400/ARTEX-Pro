<h2 align="center"><a href="https://github.com/wpsec/ARTEX-Pro/tree/main">ARTEX-Pro 正式版</a></h2>
<p align="center"><code>main</code> 为 ARTEX-Pro 正式主分支 · 日常开发：<code>artex-dev</code> · 原生 ARTEX 源码备份：<code>artex-native-backup</code></p>

<div align="center">

# ARTEX-Pro

AI 自主渗透测试系统（Go 后端 + Next.js 前端）

**ARTEX-Pro 是基于原始 ARTEX 项目源码继续开发的独立修改版本，由当前仓库独立维护版本与发布；原始项目由 Autumn-27 创建。项目来源和许可说明见 [NOTICE.md](NOTICE.md)。**

**原始项目已停止维护。当前仓库独立维护源码、Docker Compose、容器镜像与 Release。**

</div>

---

## 截图预览

> 截图使用演示数据（`NEXT_PUBLIC_MOCK=1` 模拟模式）。

| 仪表盘（总览 / LLM Token 消耗 / 活动流 / 发现） | 任务列表 |
| :---: | :---: |
| ![仪表盘](screenshots/artex-pro-dashboard.png) | ![任务列表](screenshots/artex-pro-tasks.png) |

| 资产覆盖图 | 任务报告 |
| :---: | :---: |
| ![资产覆盖图](screenshots/artex-pro-coverage.png) | ![任务报告](screenshots/artex-pro-report.png) |

| 系统配置 | 拦截规则 |
| :---: | :---: |
| ![系统配置](screenshots/artex-pro-settings.png) | ![拦截规则](screenshots/artex-pro-intercept.png) |

| Agent 管理 | 流量录制 |
| :---: | :---: |
| ![Agent 管理](screenshots/artex-pro-agents.png) | ![流量录制](screenshots/artex-pro-traffic.png) |

---

## 部署方式

ARTEX-Pro 以 Docker Compose 运行：ARTEX-Pro、PostgreSQL、Sandbox Supervisor 与受控 Sandbox Egress 四个常驻服务。Sandbox 是蜜罐识别与规避任务的执行边界。支持 Linux `amd64` / `arm64` Docker daemon；macOS 或 Windows 上的 Docker Desktop 使用其 Linux daemon 自动选择匹配镜像。

### 方式一：直接拉取镜像仓库镜像启动

需要 Docker Engine 和 Docker Compose。首次安装运行：

```bash
./install.sh
```

选择 `1) 全部 Docker 安装`。安装脚本会生成本机 `.env`（随机 PostgreSQL 密码、数据目录，权限 `0600`）与 `.env.sandbox`（Sandbox 宿主机目录与从镜像固定下来的 `ARTEX_SANDBOX_IMAGE` digest），拉取 `ghcr.io/wpsec/artex-pro:${ARTEX_TAG:-latest}` 镜像，并启动 ARTEX-Pro、PostgreSQL、Sandbox Supervisor 与受控 egress。首次运行会自动初始化 mTLS 证书与令牌；有效材料继续沿用，缺失、过期或权限不符合要求时由部署流程自动重新生成。

`.env` 不要提交到仓库。默认使用 `ARTEX_TAG=latest`；如需固定版本，可在 `.env` 中设置 `ARTEX_TAG=0.3.21`。

首次启动完成后打开 **http://localhost:8787**，进入 `/setup` 设置管理员密码。登录页会在当前浏览器记住已确认的《使用须知》版本，须知更新后需重新确认。

手动部署或自定义 Sandbox 路径时，先准备配置，再运行部署入口：

```bash
cp .env.example .env
cp .env.sandbox.example .env.sandbox
chmod 600 .env .env.sandbox
```

在 `.env` 设置 `POSTGRES_PASSWORD`、`ARTEX_DATA_DIR`（应用数据根目录，默认 `./data`）与 `ARTEX_TAG`；在 `.env.sandbox` 填写绝对宿主机路径、受保护网段和带 Digest 的发布镜像，重点包括：

- `ARTEX_SANDBOX_HOST_DIR`：Sandbox 宿主机状态目录（证书、令牌等）。
- `ARTEX_SANDBOX_DATA_HOST_DIR`：必须与 `.env` 中的 `ARTEX_DATA_DIR` 指向同一绝对目录。
- `ARTEX_SANDBOX_SKILLS_SOURCE`：技能目录的绝对路径。
- `ARTEX_SANDBOX_IMAGE`：带 digest 的镜像，如 `ghcr.io/wpsec/artex-pro@sha256:<digest>`；可从镜像仓库或 `docker image inspect` 的 `RepoDigests` 获取，`./install.sh` 会自动拉取并固定 digest。
- `ARTEX_SANDBOX_CONTROL_SUBNET`、`ARTEX_SANDBOX_TASK_NETWORK_POOL`、`ARTEX_SANDBOX_PROTECTED_CIDRS` 及各容器名称与固定地址保持模板中的互不重叠规划。

校验配置并启动（启动前要求没有活动 Runner）：

```bash
scripts/deploy.sh config
scripts/deploy.sh
```

部署入口会先做不输出凭据的 Compose 校验，再同时启动 `postgres`、`artex`、`sandbox-egress` 与 `sandbox-supervisor`；容器健康后继续验证 ARTEX 到 Sandbox Supervisor 的 mTLS 连接与沙箱依赖状态，通过后才报告启动成功。证书和令牌的生成或修复需要管理员权限，脚本会调用 `sudo`。

若页面提示沙箱未就绪，在安装目录执行 `bash scripts/deploy.sh doctor` 查看容器状态与 mTLS 就绪结果（只查询现有服务，失败时返回非零退出码）。确认任务已结束或暂停后执行 `bash scripts/deploy.sh recover` 恢复服务；脚本发现沙箱已就绪时直接退出，需要恢复时会检查活动 Runner、启动 PostgreSQL（沿用现有容器和数据卷）并按当前配置重建三个沙箱相关服务。

### 方式二：本地构建启动

从当前工作树构建并启动完整部署（包含 Sandbox 服务）。需要 Docker Engine、Docker Compose、Go 1.26.12+、Node.js/npm 和 `rsync`（macOS 或 Linux）。

先准备配置：可以运行 `./install.sh --prepare-only` 生成 `.env` 和随机数据库密码（不创建 `.env.sandbox`，不启动容器），也可以手动复制模板并编辑：

```bash
cp .env.example .env
cp .env.sandbox.example .env.sandbox
chmod 600 .env .env.sandbox
```

按上一节说明填写 `.env.sandbox` 的绝对路径，并保证 `ARTEX_SANDBOX_DATA_HOST_DIR` 与 `.env` 的 `ARTEX_DATA_DIR` 一致。本地构建模式下部署脚本会把 `ARTEX_SANDBOX_IMAGE` 设为本地镜像 `artex-pro-dev:local`，不需要 digest。

构建并启动：

```bash
bash scripts/deploy.sh up --local
```

`--local` 会调用 `build.sh` 从当前工作树构建前端静态资源与 Linux 二进制（以 `-tags embedui` 编译并内嵌前端），再用 `docker-compose.local.yml` 构建本地镜像 `artex-pro-dev:local`，然后启动四个服务并检查 mTLS 就绪；ARTEX、egress、Supervisor 与任务 Runner 使用同一构建结果。可设置 `ARTEX_VERSION=<版本串>` 指定构建版本（默认取 `git describe`）；已有依赖时可加 `ARTEX_SKIP_NPM_CI=1` 跳过 `npm ci`。

不要直接以普通 `go build ./cmd/artex` 产物构建发布容器；该二进制只适合搭配 Next.js 开发服务器，会使容器内的页面路由返回“前端未内嵌”。本地开发模式下的不带 Sandbox 运行方式见下方[开发](#开发)章节。

### 沙箱隔离说明

- 生产部署默认启用 Sandbox Supervisor 与受控 egress，它们是蜜罐识别与规避任务的执行边界，不是可选附加组件。不要以单独的 `docker-compose.yml` 作为生产入口；它与 `docker-compose.local.yml` 的组合只保留给本地开发。
- 每个任务 Runner 以非 root 用户运行，移除全部 Linux capabilities、启用 `no-new-privileges`、使用 Docker 内置 seccomp profile，并使用独立内部网络与受限文件系统，不能直接访问控制面。Supervisor 是控制面中唯一挂载 Docker socket 的服务；egress 是 Runner 唯一的目标访问出口，按任务范围、蜜罐规避规则与任务拦截规则校验并记录流量。
- 「系统配置 → 任务与执行 → 沙箱隔离」中的「沙箱隔离与蜜罐捕获对抗」总开关默认开启；升级保留已保存的选择和已有任务策略。未配置或健康检查未通过时，系统会拒绝创建需要隔离的任务。
- 该隔离仍共享宿主 Linux 内核；若需要抵御容器运行时或内核漏洞，应将沙箱放在专用虚拟机或 microVM 等环境中，并及时更新宿主内核、Docker Engine 与运行时。
- Docker 恢复后，常驻容器按重启策略启动，Supervisor 清理遗留 Runner 并重新检查依赖。创建隔离任务时，控制面会为临时连接故障或 Supervisor 尚未就绪等待最多 30 秒，只有就绪检查通过才会创建任务。Docker 停机期间沙箱无法执行，已经中断的 Runner 命令需按任务状态处理。

### 反向代理部署（HTTPS / 只开放 443）

前端和 API/SSE 都由同一个后端端口（默认 `:8787`）提供，实时活动流默认走**同源**地址，因此**无需配置 `NEXT_PUBLIC_SSE_BASE`**，公网只开放 443、把 8787 留在内网即可。

SSE 是长连接 + 持续推送，反代**必须关闭缓冲**，否则浏览器能连上却收不到事件（表现为活动流一直转圈）。Nginx 示例：

```nginx
server {
    listen 443 ssl;
    server_name your.domain.com;
    # ssl_certificate / ssl_certificate_key ...

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;

        # SSE 关键项：关缓冲、长超时、HTTP/1.1
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
    }
}
```

> 仅当 SSE 需要走与页面不同的来源（如独立子域）时，才在**构建期**设置 `NEXT_PUBLIC_SSE_BASE`（该变量在 `next build` 时固化进静态包，容器运行时再设无效）。

---

## 日常使用

首次部署完成后，每次使用前在仓库目录启动已有服务并确认状态即可，不需要重新编译：

```bash
# 启动 / 重建完整部署（生产镜像；本地镜像模式在命令末尾加 --local）
bash scripts/deploy.sh

# 查看容器状态与沙箱 mTLS 就绪结果
bash scripts/deploy.sh doctor
```

然后打开 **http://localhost:8787**（首次访问进入 `/setup` 设置管理员密码）。查看实时日志：

```bash
docker compose --env-file .env --env-file .env.sandbox \
  -f docker-compose.yml -f docker-compose.sandbox.yml logs -f artex
```

本地镜像模式在命令中再加 `-f docker-compose.local.yml`。

结束本次使用并保留数据库和本地文件：

```bash
docker compose --env-file .env --env-file .env.sandbox \
  -f docker-compose.yml -f docker-compose.sandbox.yml down
```

`down` 会移除当前 Compose 定义的容器，但保留 PostgreSQL 卷 `pgdata` 以及 `ARTEX_DATA_DIR`（默认 `./data/`）中的流量、任务与聊天文件、认证和加密材料；下次仍用上面的启动命令恢复。旧版本遗留的 orphan 容器不会随 `down` 自动删除；确认无用后可在 `up -d` 时加 `--remove-orphans` 清理容器，镜像和数据卷不会被删除。

升级版本：

1. 同时备份 PostgreSQL 与 `ARTEX_DATA_DIR`（迁移或完整备份时两者需成对保存）。
2. 确认没有正在执行的 Runner（任务需先暂停或停止；已暂停的 Runner 会保留）。
3. 直接拉取镜像启动的部署修改 `.env` 中的 `ARTEX_TAG`（或 `.env.sandbox` 的 digest），再运行 `bash scripts/deploy.sh`；本地构建部署重新运行 `bash scripts/deploy.sh up --local`。
4. 升级前检查、兼容性与回退要求见 [CHANGELOG](CHANGELOG.md) 与 [v0.3.21 发布说明](dev_docs/dev/2026-12-22-0.3.21发布说明.md)。

从同一 checkout 启动多个实例时，要为每个实例设置不同的 `ARTEX_DATA_DIR` 和唯一的 `COMPOSE_PROJECT_NAME`（否则会共用 PostgreSQL 卷）；启用 Sandbox 的多实例还需配置独立容器名、宿主机状态目录和不重叠网络。

---

## 配置

**部署配置（`.env` / `.env.sandbox`）**：模板见 [.env.example](.env.example) 与 [.env.sandbox.example](.env.sandbox.example)。

- `.env`：`POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB`、`ARTEX_TAG`、`ARTEX_DATA_DIR`、`ARTEX_ZAP_ENABLED`、`ARTEX_BUNDLED_MCP_DEFAULTS`，以及可选的 LLM 环境变量；同一目录运行多个实例时设置唯一的 `COMPOSE_PROJECT_NAME`。
- `.env.sandbox`：Sandbox 宿主机目录、受保护网段、容器名与控制网络固定地址、Runner 资源配额（`ARTEX_SANDBOX_RUNNER_CPUS` / `MEMORY` / `PIDS`）与 `ARTEX_SANDBOX_IMAGE`；其中 `ARTEX_SANDBOX_DATA_HOST_DIR` 必须与 `.env` 的 `ARTEX_DATA_DIR` 指向同一绝对目录。

**LLM**：`export ANTHROPIC_API_KEY=sk-...`（或 `OPENAI_API_KEY`），也可在 UI 的「LLM 配置」页填写。可选：`ARTEX_LLM_PROVIDER` / `ARTEX_LLM_MODEL` / `ARTEX_LLM_BASE_URL` / `ARTEX_LLM_PROXY`。

**并发**：每个任务的 work agent 数在「系统配置」里配置（默认 3）。

**任务运行**：任务可设置每日运行时段，窗口结束后自动暂停，开放后由人工确认开始或继续，见 [任务运行窗口](docs/2026-11-26-任务运行窗口.md)。任务还可设置累计 Token 上限，达到上限后自动暂停并发送通知，暂停期间可以调整上限。

**默认值**：新部署首次启动时，流量捕获、Agent 自动绑定已核实流量、网络搜索和 planner/worker 操作约束注入默认开启；noa 上下文压缩默认开启，原始对话和工具结果按会话归档至 `ARTEX_DATA_DIR/noa`；内置命令拦截规则默认生效。默认搜索使用 DDGS，无需 API Key。已有数据库的设置不会因升级被覆盖，可在系统配置中调整。

**ZAP**：在「系统配置 → MCP」中可以查看 ZAP 工具。新部署会自动创建并授权内置 ZAP MCP；若不需要 Web 扫描，可在 `.env` 中设置 `ARTEX_ZAP_ENABLED=false`。

**数据与备份**：`ARTEX_DATA_DIR` 保存流量、任务与聊天文件、认证和加密材料及 noa 原始对话归档；PostgreSQL 数据保存在 Compose 项目命名卷 `pgdata`。迁移或完整备份时需同时保存二者；只重建 PostgreSQL 卷不会清除流量、工作区或任务文件。

---

## 开发

需要 Docker Engine、Docker Compose、Go 1.26.12+、Node.js/npm 和 `rsync`。开发和测试只使用隔离的 PostgreSQL，禁止连接生产数据库。

### 本地运行

不带 Sandbox 的本地 Compose（仅 ARTEX-Pro + PostgreSQL）：

```bash
cp .env.example .env
chmod 600 .env
# 在 .env 设置 POSTGRES_PASSWORD
docker compose -f docker-compose.yml -f docker-compose.local.yml up -d
```

需要测试蜜罐识别与规避沙箱时，使用上一节「方式二：本地构建启动」的 `scripts/deploy.sh up --local`（启动前要求没有活动 Runner）。

`./dev.sh` 同时启动 Go 后端、流量代理和 Next.js 开发服务器，会占用 `8787`、`8788` 和 `5173` 端口；若本地 Compose 的 ARTEX-Pro 容器正在运行，先停止该服务避免端口冲突：

```bash
docker compose -f docker-compose.yml -f docker-compose.local.yml stop artex
./dev.sh    # 后端(:8787) + 流量代理(:8788) + 前端 next dev(:5173) → http://localhost:5173
# Ctrl-C 退出 ./dev.sh 后
docker compose -f docker-compose.yml -f docker-compose.local.yml up -d artex
```

前端代码位于 `web/`，API 请求在开发时代理到 `:8787`。开发前端使用标准 `3000` 或 `5173` 端口时，SSE 默认直连 Go 后端 `:8787`，绕过 Next.js 对流式响应的缓冲；若 Next dev 使用其他端口，启动前设置 `NEXT_PUBLIC_SSE_BASE` 为后端基址。

- 后端：`go run ./cmd/artex`（不带 `-tags embedui` 则不内嵌前端）
- 前端：`cd web && npm run dev`（`/api` 反代到后端，带热更新）
- Mock 预览（无后端）：`cd web && NEXT_PUBLIC_MOCK=1 npm run dev`

本地直接运行后端时，需通过 `ARTEX_PG_DSN` 或 `config.json` 指向隔离数据库；不要将数据库凭据、LLM Key 或 Token 写入源码和文档。

### 检查与测试

提交前至少运行与改动对应的检查：

```bash
gofmt -w <修改的 Go 文件>
go test ./agent ./server ./sandbox
(cd web && npm run check)
git diff --check
```

需要 PostgreSQL 的集成测试须显式连接隔离测试库，未配置时部分用例会跳过。运行 `go run ./scripts/test-go-isolated` 前，为 `ARTEX_PG_DSN` 和 `ARTEX_TEST_PG_DSN` 指定本机回环测试库，库名须含独立的 `test` 标记；使用 Unix 套接字时，URL 不填主机，通过单个 `host` 参数指定系统临时目录下的 `artex-pg-test-*/socket`，库名以 `artex_test_` 开头；其他可用查询参数为 `sslmode`、`connect_timeout` 和 `application_name`。

临时 PostgreSQL 测试库示例（仅监听本机；停止容器后测试数据随容器移除）：

```bash
export ARTEX_TEST_PG_PASSWORD='<本机临时随机密码>'
docker run --rm -d --name artex-test-postgres \
  -e POSTGRES_USER=artex_test \
  -e POSTGRES_PASSWORD="$ARTEX_TEST_PG_PASSWORD" \
  -e POSTGRES_DB=artex_test \
  -p 127.0.0.1:15432:5432 postgres:17-alpine
until docker exec artex-test-postgres pg_isready -U artex_test -d artex_test >/dev/null 2>&1; do sleep 1; done
export ARTEX_PG_DSN="postgres://artex_test:${ARTEX_TEST_PG_PASSWORD}@127.0.0.1:15432/artex_test?sslmode=disable"
```

- ZAP 定向测试：

  ```bash
  go test ./cmd/artex -run 'Test(RedactingWriterRedactsSecretAcrossWrites|WriteZAPConfigIsPrivate|StartZAPRuntimeDisabledByDefault|StartZAPRuntimeRequiresKeyWhenEnabled)$' -count=1
  ```

- MCP 凭据与管理 API 定向测试（先将 `ARTEX_PG_DSN` 指向隔离测试库）：

  ```bash
  ARTEX_PG_DSN='<隔离测试库 DSN>' go test ./server -run 'Test(MgmtAPI|ResolveMCPEnvWithLookup|ResolveMCPEnvWithLookupMissingSecret|ResolveMCPEnvWithLookupRejectsMalformedReference|ResolveMCPEnvKeepsReferenceOutOfStoredConfig|ConnectMCPHTTPResolvesSecretAsHeader)$' -count=1
  ```

- 前端单元测试：`cd web && npm run test:unit`（自动发现 `src/**/*.test.ts` 与 `src/**/*.test.mjs`）
- 前端浏览器回归：`cd web && npm ci && npx playwright install chromium && npm run test:e2e`
- 全 Go 隔离回归：`go run ./scripts/test-go-isolated`（为每个包创建独立的临时测试库并以 `-p 1` 运行，结束后删除）
- 全 Go 回归：`go test $(go list ./... | grep -v '/data/tasks/')`；本地 `data/tasks` 下忽略的历史 Go 文件不属于仓库测试包
- 检查与测试只使用隔离测试库，结束后移除一次性测试数据库：

  ```bash
  docker stop artex-test-postgres
  unset ARTEX_PG_DSN ARTEX_TEST_PG_PASSWORD
  ```

前端检查若出现既有基线问题，应在提交说明中区分新增问题与既有问题，避免无关的全文件格式化。

### MCP 预设试用

默认 Compose 开发部署只启动 ARTEX-Pro 和 PostgreSQL；完整部署还包含 Sandbox Supervisor 与受控 egress。ZAP 作为 ARTEX-Pro 容器内的进程运行，首次初始化后会在 MCP 页面显示，并向内置 Agent 提供工具。通用 MCP 管理仍可连接用户自行部署的外部服务。

- **OWASP ZAP**：ZAP `2.17.0` 和 MCP Integration add-on `0.4.0` 随 ARTEX-Pro 镜像提供，并默认启动。需要节省本机资源时，可在 `.env` 中设 `ARTEX_ZAP_ENABLED=false`。
- **Web/API 命令行工具**：镜像预装 ffuf `2.3.0` 和 sqlmap `1.10.11.9#dev`，Agent 在授权 Web/API 任务中通过 Bash 按需调用，不会作为常驻服务运行。ffuf 默认提供 `/opt/artex/wordlists/web-common.txt` 小型路径字典。sqlmap 随镜像保留完整源码、上游 `tamper/` 脚本与许可证；ARTEX-Pro 不默认启用绕过脚本，也不自动选择脚本。许可说明见 [第三方软件声明](THIRD_PARTY_NOTICES.md)。
- **资源参考**：镜像较记录的工具拓展前基线增加约 `34.8 MiB`。断网临时容器中的单次峰值为 ffuf `27.8 MiB`、SQLMap `56.1 MiB`、Puppeteer Core + Chromium `215.2 MiB`，均包含各自运行时和测试 fixture，不是 ARTEX-Pro 常驻进程开销，也不能相加。最新一次无任务采样中 ARTEX-Pro 为 `515.8 MiB`、PostgreSQL 为 `773.2 MiB`；这是单点值，不代表持续空闲基线或峰值。
- **候选工具评估**：Nuclei 和 Schemathesis 仅在隔离靶场中用于能力对照，未打包进 ARTEX-Pro 镜像，也不会由 ARTEX-Pro 自动启动。
- **范围限制**：启用任务允许白名单时，ARTEX-Pro 会拦截资产绑定意图中的范围外资产；单用户本地部署不会在网络层限制 Bash/CLI 任意 URL。启动扫描前仍须核实授权目标和排除范围。
- ZAP 的传统 Spider、被动扫描和主动扫描默认可用。AJAX Spider / Client Spider 的 Firefox 浏览器支持需要额外浏览器与驱动，当前默认镜像未包含；可用内置 Playwright MCP 探索现代 SPA。详见 [ZAP Selenium 文档](https://www.zaproxy.org/docs/desktop/addons/selenium/)。

### 内置 Skill

ARTEX-Pro 默认包含 Web、API、代码审查和内网测试工作流 Skill，无需单独安装。任务路由会区分 API 盘点与安全测试；Web/API 安全测试会调用 ZAP。内网/AD 流程可通过通用 MCP 配置接入外部目录分析服务；未接入时会继续执行其他可用检查。

启用 Browser MCP 后可用于交互式页面操作；`playwright-cli` 随 ARTEX-Pro 镜像提供，用于可复现脚本和测试产物，同一操作不要重复启动两种浏览器入口。

LLM 密钥仍需由使用者在系统设置中配置。不要提交 `.env`。

### 发现候选审核与手动复测

Worker 通过 `report_finding` 提交发现候选与证据，不直接写入正式发现或报告。Planner 逐条审核候选：证据支持的新发现执行 `accept`，同一端点、同一漏洞家族且根因兼容的已有主发现执行 `merge`，误报、证据不足或需返工执行 `reject`。只有新建的正式发现才触发 Reporter 撰写详细报告与交付报告；合并、驳回不生成新报告。

任务详情的「复测」页签可分页选择本任务的漏洞、查看历次结论和证据，并手动发起复测。启动后保留当前页签，显示转圈图标和「复测中」；确认修复后同步更新漏洞状态。

在漏洞列表每行操作区点击「复测」，或在漏洞详情的「漏洞复测」区域点击「发起复测」，填写可选的修复版本、测试条件或限制，系统会创建独立的复测 Agent 会话，启动后保留当前页面。列表的平铺、按任务分组和资产视图均支持该入口；复测运行时显示转圈图标和「复测中」，需要查看时点击进入对应会话，结束后恢复「复测」。复测无需重新启动原扫描任务，结论分为「仍可复现」「已修复」「无法确认」，每次的结论、证据和会话链接保存在漏洞详情中。

新版后端首次启动会预置可编辑的「漏洞复测」（`retester`）Agent，可在 Agent 管理中配置提示词、LLM、运行预算和工具。默认使用其绑定的 LLM，未绑定则使用全局激活配置。复测会话成功完成且结论为「已修复」时，系统自动将漏洞处置状态改为「已修复」；执行中、失败、停止或其他结论保留原状态。原始证据和报告始终保留。也可在状态下拉菜单中手动选择「已修复」。同一漏洞正在复测时复用已有会话，停止、失败或服务重启后可重新发起。

任务归档会同步保留复测记录与报告恢复状态。

---

## 系统技术架构

ARTEX-Pro 是一套 **LLM 多 agent 驱动的自主渗透系统**：Go 单体后端（内嵌 Next.js 前端）+ PostgreSQL，agent 能力由 [`norma`](https://github.com/Autumn-27/norma) SDK 提供（`agentcore` / `tool` / `permission` / `harness` / `memory` / `transcript`）。核心是**双图架构**，以及围绕它的两条自主性机制：**worker 间过程级信息交换**与 **planner 多轮共享 todolist 稳定攻击链路**；蜜罐识别与规避任务使用独立的 Sandbox Runner 与受控 egress 作为执行边界。

### 总体分层

```mermaid
flowchart TB
  subgraph FE["前端 Next.js（go:embed 内嵌单二进制）"]
    UI["仪表盘 · 任务 · 发现 · 资产 · 覆盖图 · 流量 · 系统配置"]
  end
  subgraph SRV["server（Go net/http）"]
    API["REST /api/*　JWT 鉴权　SSE"]
    ENG["engine 调度循环"]
    MGR["Manager　任务/引擎/store 生命周期"]
  end
  subgraph AG["agent（norma SDK）"]
    GO["goals　目标分解 + 提取范围"]
    PL["planner　规划者（唯一意图生成者）"]
    WK["worker　执行者 ×N"]
    MA["mainagent　人在环路"]
  end
  subgraph DB["PostgreSQL"]
    AGRAPH["资产图　assets / companies / task_scope"]
    EGRAPH["探索图　exploration_nodes / anchors / activity"]
  end
  subgraph SUB["支撑子系统"]
    PROXY["流量记录代理　MITM + CA 留痕"]
    GUARD["guard / intercept　工具审批门"]
    ENR["enrich　DNS / HTTP 异步补全"]
    EXT["MCP · skills · memory · report"]
  end
  subgraph SBX["Sandbox 隔离执行"]
    SUP["Sandbox Supervisor　mTLS + 短期能力票据"]
    EG["Sandbox egress　唯一出口 · 策略校验"]
    RUN["Worker Runner　每任务一个 · 非 root"]
  end

  UI -->|HTTP| API
  API --> MGR --> ENG
  ENG --> PL
  ENG --> WK
  API --> MA
  API --> GO
  PL --> DB
  WK --> DB
  MA --> DB
  GO --> DB
  WK -->|"Bash / HTTP 全程留痕"| PROXY
  WK --> GUARD
  WK --> ENR
  PL -.-> EXT
  WK -.-> EXT
  MA -.-> EXT
  API -->|"mTLS · 能力票据"| SUP
  SUP -->|"创建 / 回收"| RUN
  WK -.->|"隔离任务命令"| RUN
  RUN -->|"唯一网络出口"| EG
  EG -->|"策略校验与流量记录"| API
```

| 层 | 职责 |
| --- | --- |
| **前端** | Next.js 静态导出，`go:embed` 内嵌进单二进制；两级导航的系统配置、任务/资产/探索链路/覆盖图可视化与人在环路对话 |
| **server** | `net/http` 路由 + JWT 鉴权 + SSE；`Manager` 托管任务、引擎、DB store 的生命周期 |
| **engine** | 每任务一个 `plannerLoop` + N 个 worker goroutine；意图领取、超时/暂停/drain、沙箱 Runner 生命周期 |
| **agent** | goals / planner / worker / mainagent，`ToolSet` 把双图暴露成 LLM 工具；Worker 提交候选由 Planner 统一审核 |
| **db** | 双图的 Postgres 落地（pgx）；schema 随 `go:embed` 每次启动幂等建表；证据快照、复测与任务归档（格式 6） |
| **支撑** | 记录型 MITM 代理、审批门、异步补全、MCP/技能/记忆/报告 |
| **sandbox** | Supervisor 只负责创建与回收任务 Runner；egress 是 Runner 唯一出口，按任务范围与蜜罐规则校验流量；Runner 非 root、只读根文件系统、移除 capabilities、启用 seccomp |

### 沙箱隔离与蜜罐识别与规避

```mermaid
flowchart LR
  subgraph control["控制网络 · 四个常驻容器"]
    artex["ARTEX 控制面与流量记录"]
    pg["PostgreSQL"]
    supervisor["Sandbox Supervisor"]
    egress["Sandbox egress"]
  end

  subgraph task["任务专用内部网桥 · 每任务一张"]
    runner["Worker Runner · 按需启动"]
  end

  docker["Docker Engine"]
  artex -->|"任务与审计记录"| pg
  artex -->|"mTLS · 短期能力票据"| supervisor
  supervisor -->|"唯一挂载 Docker socket"| docker
  docker -.->|"创建与回收"| runner
  supervisor -->|"Runner 协议"| runner
  runner -->|"唯一网络出口"| egress
  egress -->|"策略校验与流量记录"| artex
```

启用「沙箱隔离与蜜罐捕获对抗」的任务在需要执行时最多创建一个 Runner。Supervisor 和 egress 接入该任务的内部网桥，ARTEX 和 PostgreSQL 留在控制网络。Runner 不能直接访问控制面；其命令、文件与目标访问经受限能力协议与 egress 策略处理。

蜜罐识别与规避启用后，Runner 在探测目标时记录 HTTP/TCP 服务观测；控制面在任务内保存目标侧风险记录与 LLM 评估，明确的高置信度线索会立即规避关联资产并停止相关工作，中低置信度线索只上报操作员复核，不会尝试反制或绕过目标防护。沙箱出口拦截内网和受保护地址、已配置的任务拦截目标，以及命中蜜罐捕获规则的服务或 URL 特征。

### 双图架构：探索图 + 资产图

系统把「**目标是什么**」和「**测到了什么程度**」拆成两张相互独立、又通过锚点相连的图：

- **资产图（Asset Graph，全局共享）**：跨任务同一份的资产真值库。节点为 `root_domain / subdomain / ip / service / app / endpoint`，归属公司；域名→子域→服务→端点的父子关系与去重 key 全部由程序计算，agent 只提交原始信息。
- **探索图（Exploration Graph，每任务独立）**：一次任务的“思考与推进”过程。节点为 `goal（目标）/ intent（意图）/ fact（事实）/ finding（漏洞）/ hint（提示）`，靠 `spawns / derived_from / yields / proves` 等边连成**血缘链**，回答“哪个方向派生自哪些事实、产出了什么”。
- **两图靠锚点相连**：`exploration_anchors(node_id, asset_id)` 把意图/事实/漏洞锚定到具体资产上——于是既能从“探索方向”看它打的是哪些资产，也能从“某个资产”反查它在本任务被哪些意图测过、得出过哪些事实。这也支撑了**资产测试覆盖度**与**资产覆盖图**（范围内资产 + 已测高亮）。

```mermaid
flowchart LR
  subgraph EG["探索图（每任务独立 · 推进链）"]
    direction TB
    G["goal 目标"]
    I1["intent 意图 A"]
    F1["fact 事实"]
    I2["intent 意图 B"]
    FD["finding 漏洞"]
    G -->|spawns| I1
    I1 -->|yields| F1
    F1 -->|derived_from| I2
    I2 -->|proves| FD
  end
  subgraph AG["资产图（全局共享 · 真值库）"]
    direction TB
    RD["root_domain"]
    SD["subdomain"]
    SV["service"]
    EP["endpoint"]
    RD --> SD --> SV --> EP
  end
  I1 -. anchor .-> SD
  F1 -. anchor .-> SV
  I2 -. anchor .-> EP
  FD -. anchor .-> EP
```

> 分工：**planner** 读探索图态势、判目标、只在有未覆盖的新方向时派**意图**进 frontier；**worker** 领**一条意图**、用真实工具执行、把新资产/事实/漏洞写回两图后即停。资产图是共享事实，探索图是每任务的推进链。

### 引擎与意图生命周期（一次探索的闭环）

引擎是**事件驱动**的闭环：图一变就唤醒 planner，planner 派意图，worker 领意图执行并写回，写回又触发下一轮——直到目标被证明（`prove_goal`）。

```mermaid
sequenceDiagram
  autonumber
  participant EV as 图变更 debounce
  participant P as planner
  participant FR as frontier 意图队列
  participant W as worker
  participant PX as 记录代理
  participant DB as 双图 + activity

  EV-->>P: 唤醒
  P->>DB: 读态势(graph_overview 预取 + coverage/scope)
  P->>FR: 派 0..N 个意图(带 asset_ids)
  Note over P,FR: 大多数唤醒派 0 个——无新方向即结束
  W->>FR: claimNext 领一条意图
  W->>DB: 取意图 asset_ids 的原始资产作为初始信息
  W->>PX: 真实工具执行(Kali / Bash / HTTP)
  PX-->>W: 响应(全程留痕 + CA 验证)
  W->>DB: 写回 fact / asset / finding + 每步 activity
  DB-->>EV: 图变更
  EV-->>P: 再次唤醒(闭环)
```

### 发现候选、证据与归档

- **候选审核**：Worker 的 `report_finding` 只提交候选（`finding_candidates` 与候选流量证据），Planner 审核时在单一事务内锁定任务并执行 `accept` / `merge` / `reject`；新建的正式发现才触发 Reporter 撰写报告。
- **证据与报告**：流量证据以快照（`traffic_evidence_snapshots`）与绑定（`finding_traffic_bindings`）保存；正式发现持有 `evidence_version`，引用核验状态为 `not_assessed` / `matched` / `unmatched`。Reporter 更新报告、引用与反证在同一事务内按版本写入；证据变化会使旧报告版本失效。
- **复测与恢复**：手动复测会话、漏洞复测记录（`finding_retests`）与自动报告恢复（`finding_report_recoveries`）随任务归档恢复。
- **任务归档**：归档写入格式 6 的快照，完整保留复测、报告恢复与目标侧蜜罐风险记录；仍可恢复格式 1 至 5 的旧归档。

### worker 间的过程级信息交换

一次深入的探索里，很多有价值的观察（某个报错、某段响应、某个隐藏参数）出现在一个 worker 的**执行过程**中，却未必被写成正式 fact。为避免重复劳动、让链路上的 worker 能站在彼此的肩膀上，worker 具备**跨 work 检索过程**的能力：

- `search_all_worker_traces(q)`：在**本任务其他 work 的执行过程**里按关键字检索（自动排除自己这条意图的步骤），命中项带 `intent_id`；
- `list_worker_traces` / `get_worker_trace(intent_id, step_ids=[…])`：先看有哪些 work 跑过，再取某个 work 具体几步的完整内容做细节交换。

这样即便探索图上还没有对应的 fact，后续 worker 也能复用他人过程中的观察——**信息在 worker 之间以“执行过程”为粒度流动**，而边界不变（每个 worker 仍只做自己领到的那条意图）。

```mermaid
flowchart LR
  WA["worker A（意图 #12）"] -->|"每步 activity"| ACT[("探索图 · activity 过程库")]
  WB["worker B（意图 #34）"] -->|"每步 activity"| ACT
  WC["worker C（意图 #56）"] ==>|"1) search_all_worker_traces(q)"| ACT
  ACT ==>|"2) 命中 A/B 的步骤（排除自己）"| WC
  WC ==>|"3) get_worker_trace(id, step_ids)"| ACT
  ACT ==>|"4) 返回完整过程内容"| WC
```

### planner 多轮共享 todolist → 稳定的攻击链路

真实攻击链往往是**有前后依赖的多步序列**（如：发现注入点 → 拿到凭据 → 横向 → 提权），一次性把这些并行派下去只会乱套。planner 因此持有一份**按任务保留、跨唤醒共享的规划待办（todolist）**：

- planner 是事件驱动的——图一变就被唤醒，但**每次唤醒是全新会话**；共享的 todolist 让它把一条串行利用链**记录一次**、然后在后续多轮里**按依赖逐步派意图**，而不是把整条链在一轮里全部前置展开；
- 每轮只对「前置步骤已完成、其依赖的 fact 已存在」的下一步派意图，并随进展更新清单（把已被 fact 满足的步骤标完成）。

```mermaid
flowchart TB
  subgraph TODO["共享 todolist（按任务保留 · 跨唤醒常驻）"]
    direction LR
    T1["1 注入点　[已完成]"]
    T2["2 取凭据　[进行中]"]
    T3["3 横向　[待前置]"]
    T4["4 提权　[待前置]"]
    T1 -.前置满足.-> T2 -.-> T3 -.-> T4
  end
  R1["第 1 轮唤醒　派意图①"] --> T1
  R2["第 2 轮（①产出 fact）　派意图②"] --> T2
  R3["第 3 轮（②产出 fact）　派意图③"] --> T3
```

于是攻击链在“事件驱动 + 无状态会话”的环境下依然**稳定推进、不重复、不错序**——这是 ARTEX-Pro 能自主走完多步利用链的关键。

### 开发文档

| 目录 | 内容 |
| --- | --- |
| `dev_docs/plan/` | 需求、方案与实施计划 |
| `dev_docs/review/` | 评审、风险和复核记录 |
| `dev_docs/dev/` | 实现说明与迁移说明 |
| `dev_docs/history/` | 已完成或已取代的记录 |
| `docs/` | 面向使用者的架构与操作文档 |

提交前同步影响到的文档。常用面向使用者文档：

- [任务运行窗口](docs/2026-11-26-任务运行窗口.md)
- [网络空间搜索引擎](docs/2026-11-27-网络空间搜索引擎.md)
- [LLM 异常暂停与通知](docs/2026-12-02-LLM异常暂停与通知.md)
- [任务蜜罐端点复核](docs/2026-12-05-任务蜜罐端点复核.md)
- [任务运行与归档](docs/2026-12-10-任务运行与归档.md)
- [操作约束与安全审计](docs/2026-12-14-操作约束与安全审计.md)
- [任务 Runner 可选运行时](docs/2026-12-20-任务Runner可选运行时.md)
- [交付报告规范](docs/交付报告规范.md)
- [漏洞流量证据](docs/漏洞流量证据.md)

---

## 许可与免责声明

### 开源协议

ARTEX-Pro 是 ARTEX 的修改版本。根目录 [LICENSE](LICENSE) 收录 GNU Affero General Public License v3.0（AGPL-3.0）完整条款；项目来源、修改日期和许可说明见 [NOTICE.md](NOTICE.md)。仓库保留了 [web/LICENSE](web/LICENSE) 中的 MIT 许可文本及版权声明。

`web/LICENSE` 没有列出具体覆盖文件。本仓库不据此宣称整个 `web/` 目录或全仓库均受该 MIT 文本许可；使用、修改或分发时，应按相关材料实际附带的版权与许可声明核对适用条款。

> **重要提示**：开源协议本身不限制软件的使用用途。以下的「使用限制」与「免责声明」是作者对使用者的额外约定与郑重声明，请务必遵守。

**ARTEX-Pro 面向渗透测试、红队演练、代码研究和技术验证，支持对客户或自有资产开展授权测试。**

### 允许使用范围

- 可用于阅读、学习与研究本项目源码，以及进行技术原理验证；
- 可根据用户提供的目标和项目要求开展渗透测试与红队演练；
- 测试范围和操作要求由用户根据项目要求确定；可通过任务约束向 Agent 提供上下文，并由已配置的拦截规则匹配工具调用。

### 禁止事项

- **严禁对未授权目标、授权范围以外目标、测试窗口以外目标或授权未包含的操作类型进行测试**；
- 严禁超出约定范围的扫描、探测、利用或攻击；
- 严禁将本工具用于非法入侵、勒索或其他犯罪活动；
- 严禁利用本工具从事违反所在国家/地区法律法规的行为。

### 合规责任

使用者须自行遵守所在国家/地区关于网络安全、数据保护与计算机犯罪的全部法律法规（在中国大陆包括但不限于《网络安全法》《数据安全法》《个人信息保护法》及相关司法解释）。**因使用本工具产生的一切法律责任与后果，均由使用者自行承担。**

### 免责声明

本项目按“现状（AS IS）”提供，不附带任何明示或默示的担保。作者及贡献者不对使用本工具（无论使用方式是否得当）所导致的任何直接或间接损失、数据丢失、系统损坏或法律纠纷承担责任。**下载、安装或使用本项目，即表示你已阅读、理解并同意上述全部条款。**