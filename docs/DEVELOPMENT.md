# 开发指南

## 前置条件

| 工具 | 版本 | 用途 |
| --- | --- | --- |
| Go | 1.22+ | 后端、测试与静态检查（`go.mod` 声明 `go 1.22`，无第三方依赖） |
| Node.js / npm | Node 20+ | Vue 3 + Vite 6 前端构建 |
| GNU Make | 可选 | 便捷任务入口（Windows 可直接运行等价命令） |
| Python | 3.10+（辅助程序与脚本） | 本地运行 helper 的语法检查与脚本（部署脚本需要 `paramiko>=3.4`） |

单元测试与 API 测试**不需要蓝牙硬件、BlueZ、D-Bus 或 root 权限**，可在 Windows 上直接运行；完整运行后端与蓝牙功能需要 Linux 宿主（D-Bus/BlueZ 与 HCI 仅在 Linux 可用）。

## 仓库布局速览

```text
cmd/server/              Go 服务入口
internal/api/            REST API、中间件与错误映射
internal/bluetooth/      蓝牙领域逻辑、负载、证据、btsnoop 解析
internal/job/            内存任务管理器
internal/sysop/          外部命令执行（无 shell）
internal/system/         主机与工具链探测
internal/testutil/       测试用 Fake Runner
internal/webui/          go:embed 静态前端与 SPA 回退
web/                     Vue 3 + Vite 前端（src/views 下 11 个视图）
deploy/docker/           Dockerfile、docker-compose.yml、entrypoint.sh
deploy/helper/           bt_helper.py 与 requirements.txt
scripts/                 install.sh / build.sh / run.sh / smoke.sh / deploy_to_remote.py
docs/                    项目文档
```

## 构建前端并内嵌到 Go 二进制

后端通过 `//go:embed all:dist` 内嵌 `internal/webui/dist`，因此构建完整二进制前需要先构建前端并把产物复制到该目录。

```bash
# 安装依赖（首次）
cd web
npm ci            # 有 package-lock.json 时；否则 npm install

# 构建前端 -> web/dist
npm run build

# 复制到 internal/webui/dist（保留 .gitkeep）
cd ..
mkdir -p internal/webui/dist
find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete
cp -r web/dist/. internal/webui/dist/

# 编译服务端 -> bin/bluetooth-test-tool
go build -trimpath -ldflags "-s -w" -o bin/bluetooth-test-tool ./cmd/server
```

使用 Makefile 的等价命令：

```bash
make web          # 必要时 npm ci/install，然后 npm run build
make build        # 构建前端、复制到 internal/webui/dist、编译 bin/bluetooth-test-tool
make clean        # 移除 bin、web/dist 与 internal/webui/dist（保留 .gitkeep）
make distclean    # 额外移除 web/node_modules
```

`scripts/build.sh` 也封装了上述流程，支持 `--skip-web` 复用已有的 `internal/webui/dist`，可用 `GO` / `NPM` 环境变量覆盖工具路径。

### Windows 开发机

- 前端构建与 Go 测试直接使用 PowerShell 等价命令（`npm ci`、`npm run build`、`go test ./...`、`go vet ./...`、`gofmt`）。
- 复制目录示例（PowerShell）：

```powershell
New-Item -ItemType Directory -Force internal/webui/dist | Out-Null
Get-ChildItem internal/webui/dist -Exclude .gitkeep | Remove-Item -Recurse -Force
Copy-Item -Recurse web/dist/* internal/webui/dist/
go build -trimpath -ldflags "-s -w" -o bin/bluetooth-test-tool.exe ./cmd/server
```

- 后端在 Windows 上可运行 API/前端，但蓝牙功能依赖 Linux D-Bus/BlueZ 与系统工具（`btmon`、`sdptool`、`l2ping`），因此**实际蓝牙测试与容器部署在 Linux 上进行**；`scripts/run.sh` 明确要求 Linux。
- 辅助脚本语法检查可用 `python -m py_compile deploy/helper/bt_helper.py` 或 `py -3 -m py_compile deploy/helper/bt_helper.py`。
- 从 Windows 远程部署到 Linux Docker 主机见 [DEPLOY.md](DEPLOY.md)（`scripts/deploy_to_remote.py`）。

## 本地 Linux 运行

```bash
# 需要 Linux + root（或 CAP_NET_ADMIN/CAP_NET_RAW）用于 HCI 操作与 btmon
sudo bash scripts/run.sh            # 构建并运行
sudo bash scripts/run.sh --no-build # 直接运行 bin/bluetooth-test-tool
```

`scripts/run.sh` 默认环境：

| 变量 | 默认 |
| --- | --- |
| `BT_LISTEN` | `0.0.0.0:18081` |
| `BT_DATA_DIR` | `<repo>/data` |
| `BT_CAPTURES_DIR` | `<BT_DATA_DIR>/captures` |
| `BT_EVIDENCE_DIR` | `<BT_DATA_DIR>/evidence` |
| `BT_RUN_DIR` | `/run/bluetooth-test-tool` |
| `BT_HELPER` | `<repo>/deploy/helper/bt_helper.py` |
| `BT_HELPER_PYTHON` | `python3` |
| `BT_ENABLE_CAPTURE` | `true` |

本地直接运行 helper 需要系统安装 `python3-dbus`、`python3-gi`（或同等的 D-Bus 绑定）与 `bleak==3.0.2`（`pip install -r deploy/helper/requirements.txt`）；访问串口嗅探器还需要 `python3-serial`；`python3 deploy/helper/bt_helper.py adapters` 可用于快速验证 D-Bus/BlueZ 访问。容器内 helper 路径为 `/opt/bt-helper/bt_helper.py`，解释器为 `/opt/bt-helper/venv/bin/python`。后端配置默认 `BT_EXTERNAL_ONLY=true`（`scripts/run.sh` 不覆盖时同样生效），如需使用本机板载蓝牙可临时导出 `BT_EXTERNAL_ONLY=false`。

## 测试与检查

```bash
# Go 格式化（写入）
make fmt

# 以下四项等价于 `make check`
make fmt-check    # gofmt 检查 cmd internal version.go
make vet          # go vet ./...
make test         # go test -race -count=1 ./...
make web          # 前端构建

# 单独运行
go test -race -count=1 ./...
go test -race ./internal/bluetooth/
go vet ./...
```

CI（`.github/workflows/ci.yml`）在 `ubuntu-latest` 上执行：安装 Go 1.22 与 Node 20 → 安装 npm 依赖 → `npm run build` → 复制前端到 `internal/webui/dist` → `gofmt -l` 检查 → `go vet ./...` → `go test -race -count=1 ./...` → 构建 `bin/bluetooth-test-tool`。CI 不访问蓝牙硬件、不启动容器、不运行真实扫描或抓包；容器镜像的运行时依赖（`bluez`、`tshark`、`python3-serial`、`pciutils`、`jq` 等）在本地/远端执行 `docker compose ... up -d --build` 时验证。

### Docker 部署后的只读冒烟验证

`scripts/smoke.sh` 不触发扫描、抓包或主动测试，依次检查：`GET /api/v1/health` 的 `status=="ok"`；`/api/v1/system`、`/api/v1/adapters`、`/api/v1/scan/latest`、`/api/v1/jobs`、`/api/v1/runs`、`/api/v1/fixture` 返回 `200` 且为合法 JSON；前端首页包含 `Bluetooth Test Tool` 或 `id="app"`。启用 `BT_API_TOKEN` 时脚本自动附加 `Authorization: Bearer` 头。

```bash
bash scripts/smoke.sh http://127.0.0.1:18081
BT_API_TOKEN="<token>" bash scripts/smoke.sh http://127.0.0.1:18081
```

### 无硬件的单元/API 测试模式

- `internal/testutil.FakeRunner` 实现 `sysop.Runner`：可记录调用（`Calls` / `Called(name)`），通过 `Responses`（按命令名或 `"命令 参数..."` 完整键匹配）或自定义 `Handler` 返回 `sysop.Result`，通过 `Paths` 模拟 `LookPath`。API 测试通过注入 `FakeRunner` 模拟 Python helper（如返回适配器 JSON、GATT 结果）、`sdptool`、`btmon`、`l2ping` 输出，不需要真实 BlueZ 或设备。
- 当前测试覆盖：扫描/测试请求归一化与范围校验、SDP XML 解析、btsnoop 解析（含 BlueZ monitor datalink 2001 与拒绝垃圾输入）、发现与安全评级、BR 指标与延迟统计、证据 manifest 生命周期与校验、租约冲突、最近扫描持久化、适配器传输能力分类与能力矩阵（含 `scan-both` 优先推荐双模 BT 5.x）、USB 串口嗅探器分类（`1915:522a`、`1d50:6002`、TI Sniffle 与普通适配器）、`sniffers` 非 `null`、健康检查与令牌鉴权、扫描/识别 API、测试校验与租约 `409`、任务 API、BTSnoop 上传与运行 API、系统端点、任务管理器、sysop、webui 处理器。
- 测试中的文件系统用例使用 `t.TempDir()`，不触碰真实 `/data`；时间与随机 ID 不应作为断言依赖（使用结构/范围断言）。

### 辅助脚本语法检查

```bash
python3 -m py_compile deploy/helper/bt_helper.py
```

`deploy/helper/bt_helper.py` 仅依赖标准库 + `dbus`（`python3-dbus`）与 `bleak==3.0.2`；导入失败时同步命令应返回 `ok=false` 的 JSON 错误而非栈回溯。修改 helper 后请确保 stdout 只输出 JSON（每行一个 JSON 文档），人类可读日志写 stderr，避免破坏 Go 端流式解析。

## 编码约定

### 后端（Go）

- **仅标准库**：不新增第三方 Go 模块，保持 `go.mod` 零依赖；`CGO_ENABLED=0` 静态构建。
- **禁止 shell 拼接**：所有外部命令通过 `internal/sysop` 以参数数组执行（`runner.Run(ctx, timeout, env, name, args...)` 或 `sysop.NewManagedCommand(name, args...)`），绝不经过 `sh -c`。`sysop.FormatCommand` 仅用于日志/展示。
- **有界输入**：每个请求在 `Normalize` 中显式设置默认值与上下界（速率、时长、次数、字节数、读取数等），并在 helper 侧再做防御性校验；新增负载必须同时定义硬上限、任务超时与停止机制（stop 文件 + 信号）。
- **显式确认**：任何写入/变更类操作需单独的 `confirm*` 字段且必须在归一化时强制检查。
- **适配器租约**：任何操作适配器的入口必须在启动前验证适配器存在/可用、获取租约（同步操作 `defer ReleaseLease`，任务由 `beginJob` 获取并在 goroutine 结束释放），不得绕过 `Manager` 直接启动任务。
- **证据封装**：任务必须通过 `newRunPaths` 创建运行目录、结束前调用 `sealRun` 写 `report.md`、`result.json`、`manifest.json`；运行 ID 与文件名只能使用白名单/严格正则，禁止路径穿越；不要写运行目录之外的文件。
- **错误分层**：领域错误使用 `ValidationError`（400）、`ConflictError`（409）、`UnsupportedError`（501）、`UpstreamError`（502）；API 层通过 `handleError` 统一映射，不泄漏内部细节到日志之外。
- **任务取消**：长时间操作必须响应 `ctx.Done()`，优先优雅停止（写 stop 文件/SIGINT），超时后终止进程组；任务日志写 `job.Logf`，避免记录凭证或无关敏感信息。
- **依赖注入**：`sysop.Runner` 作为参数传入，便于测试；时间/外部命令输出通过明确字段传递。

### 辅助程序（Python）

- `bt_helper.py` stdout 仅输出 JSON（单文档或逐行事件）；stderr 用于日志；`PYTHONUNBUFFERED=1`。
- 流式负载必须输出 `worker_start` 与最终 `worker_end`（含 `status`），并遵循退出码约定（0/2/130/1）。
- 使用 `_interruptible_wait` 与 `async_pause`/`pause` 检查 stop 文件与信号，避免长时间阻塞忽略取消。
- 不引入未在 `deploy/helper/requirements.txt` 固定的依赖；当前仅 `bleak==3.0.2`（D-Bus 来自系统包）。

### 前端（Vue 3）

- 所有网络请求通过 `web/src/api.js`，错误统一为 `ApiError`；不直接拼装 `/api/v1` URL。
- 文本使用 `i18n.js` 的 `L(zh, en)` 提供中英文；样式复用 `styles.css` 变量与既有组件类，支持浅色/深色与移动端。
- 视图位于 `web/src/views/`，路由在 `web/src/router.js` 注册；新增页面纳入导航分组与 `meta.title` 双语标题。

### 提交卫生

- 不提交 `.env`、`.env.*`（除 `.env.example`）、`data/`、`runs/`、`*.btsnoop`、`*.pcap*`、`web/dist`、`web/node_modules`、`bin/`、`internal/webui/dist` 产物（均已在 `.gitignore` 排除）。
- 不提交真实凭证、令牌、私有 IP、设备 MAC 或个人主机信息；文档示例使用 `<host>`、`<user>`、`AA:BB:CC:DD:EE:FF` 等占位符。
- 提交前运行 `make check`（或等价的 gofmt/vet/test/前端构建），并在硬件相关改动时于授权环境手工验证扫描、识别、抓包与证据校验。

## 新增测试用例 / 负载的检查清单

1. 在 `internal/bluetooth/types.go` 添加请求结构、`Normalize`（默认值与范围）、`Cases` 元数据与 `TestCase.Limits`。
2. 在 `internal/bluetooth/jobs.go` 添加 `Start*`（校验适配器、构造 plan、超时、参数数组、`beginJob`）与执行函数；在 `workload.go` 添加指标归约、发现与判读。
3. 若为流式负载，在 `deploy/helper/bt_helper.py` 添加子命令、参数解析和 `worker_end` 处理，并定义退出码语义。
4. 在 `internal/api/server.go` 注册路由，在 `handlers_tests.go` 添加处理器（复用 `decodeJSON` 与 `startJobResponse`）。
5. 在 `web/src/api.js` 暴露调用，在对应视图（BR/EDR 或 BLE）添加表单与结果展示（默认值需与后端一致），并补充中英文文案。
6. 添加归一化/指标/发现/API 校验测试；把硬上限与判读边界写入 `docs/API.md`、`docs/EVIDENCE.md` 与 `docs/SECURITY.md`。
7. 确保 `go test -race ./...`、`gofmt`、`go vet`、`npm run build` 全部通过。
