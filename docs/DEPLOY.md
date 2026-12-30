# 部署指南

Bluetooth Test Tool 以**单个 Docker 容器**交付，推荐部署在已接入蓝牙适配器的 Linux 主机上（Ubuntu 22.04/24.04 验证）。本文覆盖单容器设计、安装脚本、`.env` 配置、镜像源、远程发布、健康验证、升级回滚与故障排查。

## 单容器设计

`deploy/docker/docker-compose.yml` 定义唯一服务 `bluetooth-test-tool`：

| 配置 | 值 | 原因 |
| --- | --- | --- |
| 网络 | `network_mode: host` | 蓝牙适配器与 HCI socket 位于宿主机网络命名空间，`btmon`/`l2ping`/BlueZ 操作需要直接访问；不发布端口，容器直接监听宿主机 `BT_LISTEN`（默认 `0.0.0.0:18081`） |
| 权限 | `privileged: true` | `btmon` 需要 `CAP_NET_ADMIN`/`CAP_NET_RAW`；`l2ping` 与 HCI 操作需要原始套接字能力 |
| 卷 | `/dev/bus/usb:/dev/bus/usb` | USB 蓝牙适配器设备节点 |
| 卷 | `/run/dbus:/run/dbus` | 访问宿主 system D-Bus（`bluetoothd`）；容器内不启动 `bluetoothd` |
| 卷 | `bt-data:/data`（命名卷） | 持久化扫描结果、证据运行与抓包；容器重建不丢失 |
| 环境 | `BT_*` 与 `TZ` | 见下文配置表 |
| 启动 | `init: true`、`stop_grace_period: 25s` | 正确转发信号；SIGTERM 后 Go 进程优雅关闭 HTTP（15 秒）并取消/回收任务 |
| 健康检查 | `curl http://127.0.0.1:<port>/api/v1/health`（端口从 `BT_LISTEN` 解析） | 间隔 15s、超时 5s、重试 5 次、启动宽限 10s |
| 日志 | `json-file`，单文件 20 MiB、保留 3 个 | 限制容器日志占用 |

镜像为三阶段构建（`deploy/docker/Dockerfile`）：

1. `web-builder`：Ubuntu 24.04 + Node 20.19.0（官方 tarball），`npm ci`/`npm install` 后 `npm run build` 生成 `web/dist`。
2. `go-builder`：Ubuntu 24.04 + Go 1.22.12（官方 tarball），复制前端产物到 `internal/webui/dist`，`CGO_ENABLED=0 go build` 生成静态二进制。
3. 运行时：Ubuntu 24.04 + `bluez`、`bluez-tools`、`python3`、`python3-venv`、`python3-dbus`、`python3-gi`、`usbutils`、`iproute2`、`procps`、`psmisc`、`rfkill`、`curl`、`tcpdump`；创建 `/opt/bt-helper/venv`（`--system-site-packages`）并从 `BT_PIP_INDEX_URL` 安装 `bleak==3.0.2`；复制 `bt_helper.py`、Go 二进制与 `entrypoint.sh`。

`entrypoint.sh` 仅创建运行/数据目录并打印可见适配器与 D-Bus socket 状态，然后 `exec` Go 进程作为 PID 1 的替代；不修改宿主机适配器或 `bluetoothd` 状态，不执行 `rfkill unblock`。

### 端口与 WiFi Test Tool 共存

本工具默认监听 `18081`，与同机 WiFi Test Tool 的默认 `18080` 区分。由于使用 `network_mode: host`，端口直接占用宿主机端口，不由 Docker 发布映射；如修改 `BT_LISTEN`，健康检查会自动使用新端口。

## 配置：`.env`

模板见仓库根目录 [.env.example](../.env.example)。复制为 `.env` 后由 Compose 显式加载：

```bash
cp .env.example .env
chmod 600 .env   # 含令牌时尤其重要；.env 已在 .gitignore 中排除
```

运行相关变量：

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `BT_LISTEN` | `0.0.0.0:18081` | 监听地址；健康检查端口动态解析 |
| `BT_API_TOKEN` | 空 | 可选令牌；非空时保护除 `/api/v1/health` 外的 `/api/v1/*` |
| `BT_DATA_DIR` | `/data` | 数据根目录（挂载 `bt-data` 卷） |
| `BT_EVIDENCE_DIR` | `/data/evidence` | 证据运行目录 |
| `BT_CAPTURES_DIR` | `/data/captures` | 抓包目录 |
| `BT_RUN_DIR` | `/run/bluetooth-test-tool` | 运行时目录（停止标记、上传临时文件） |
| `BT_HELPER` | `/opt/bt-helper/bt_helper.py` | 辅助脚本路径 |
| `BT_HELPER_PYTHON` | `/opt/bt-helper/venv/bin/python` | 辅助脚本解释器 |
| `BT_ENABLE_CAPTURE` | `true` | 是否在负载期间运行 `btmon -w capture.btsnoop`；`0/false/no/off` 关闭 |
| `BT_DEFAULT_ADAPTER` | 空 | 默认适配器（如 `hci0`）；空则自动推荐 |
| `TZ` | `Asia/Shanghai` | 容器时区 |

镜像/构建变量：

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `BT_IMAGE` | `bluetooth-test-tool:0.1.0` | 构建/运行镜像名 |
| `BT_VERSION` / `BT_REVISION` / `BT_SOURCE` | `0.1.0` / `unknown` / 仓库地址 | 写入镜像 OCI 标签 |
| `BT_UBUNTU_IMAGE` | `ubuntu:24.04` | 基础镜像 |
| `BT_GO_VERSION` / `BT_NODE_VERSION` | `1.22.12` / `20.19.0` | 构建工具链版本 |
| `BT_GO_MIRROR` | `https://go.dev/dl` | Go tarball 下载源 |
| `BT_NODE_MIRROR` | `https://nodejs.org/dist` | Node tarball 下载源 |
| `BT_NPM_REGISTRY` | `https://registry.npmjs.org` | npm registry |
| `BT_PIP_INDEX_URL` | `https://pypi.org/simple` | pip 索引（安装 bleak） |

镜像手动构建与启动：

```bash
docker compose -f deploy/docker/docker-compose.yml --env-file .env build
docker compose -f deploy/docker/docker-compose.yml --env-file .env up -d
```

国内网络可在 `.env` 中设置（或使用 `install.sh --mirror cn` 自动写入）：

```ini
BT_GO_MIRROR=https://mirrors.aliyun.com/golang
BT_NODE_MIRROR=https://npmmirror.com/mirrors/node
BT_NPM_REGISTRY=https://registry.npmmirror.com
BT_PIP_INDEX_URL=https://pypi.tuna.tsinghua.edu.cn/simple
```

## 一键安装脚本：`scripts/install.sh`

```bash
bash scripts/install.sh [options]
```

| 选项 | 说明 |
| --- | --- |
| `--mirror cn\|official` | 在 `.env` 中写入国内镜像（阿里云 Go、npmmirror Node/npm、清华 PyPI）或官方源 |
| `--port <1-65535>` | 写入 `BT_LISTEN=0.0.0.0:<port>` |
| `--token <secret>` | 写入 `BT_API_TOKEN=<secret>`（共享内网建议设置） |
| `--no-smoke` | 启动后跳过 `scripts/smoke.sh` |
| `--force-env` | 用 `.env.example` 覆盖已有 `.env` |
| `-h`, `--help` | 显示帮助 |

脚本行为：

1. 检查 `docker`、`docker compose` 与 Docker daemon 可用性（失败退出）。
2. 尽力检查宿主机 `/sys/class/bluetooth` 适配器与 `/run/dbus/system_bus_socket`，仅打印提示与警告。
3. 若 `.env` 不存在或指定 `--force-env`，从 `.env.example` 生成并 `chmod 600`；否则保留现有 `.env`。
4. 按选项改写 `.env` 中的镜像源、端口与令牌（安全替换，不经过 shell 插值）。
5. 执行 `docker compose -f deploy/docker/docker-compose.yml --env-file .env up -d --build`。
6. 轮询 `http://127.0.0.1:<port>/api/v1/health`（最多 45 次，每次 curl 超时 3 秒、间隔 2 秒）；失败时打印最近 80 行容器日志并退出。
7. 默认运行 `scripts/smoke.sh`（如配置了 `BT_API_TOKEN` 会自动带上）；打印访问地址与常用命令。

## 远程部署：Windows 源码/文档 → Linux Docker 主机

`scripts/deploy_to_remote.py` 通过 SSH/SFTP 将本地源码同步到远端 Linux Docker 主机，在远端构建并启动容器。依赖 `paramiko`（`pip install -r scripts/requirements.txt`，要求 `paramiko>=3.4`）。

### 命令与选项

```bash
python3 scripts/deploy_to_remote.py [options]
```

| 选项 | 环境变量 | 默认 | 说明 |
| --- | --- | --- | --- |
| `--host` | `BT_REMOTE_HOST` | 必填 | 远端 SSH 主机 |
| `--port` | `BT_REMOTE_PORT` | `22` | SSH 端口 |
| `--user` | `BT_REMOTE_USER` | 必填 | SSH 用户 |
| `--password` | `BT_REMOTE_PASSWORD` | 空 | SSH 密码；提供后禁用 key/agent |
| `--key` | `BT_REMOTE_KEY` | 空 | SSH 私钥路径（支持 Ed25519/RSA/ECDSA）；加密私钥需 `BT_REMOTE_KEY_PASSPHRASE` |
| `--known-hosts` | `BT_REMOTE_KNOWN_HOSTS` | 空 | 启用严格主机密钥校验（加载系统 known_hosts + 该文件，`RejectPolicy`）；省略时接受未知主机密钥 |
| `--remote-dir` | `BT_REMOTE_DIR` | `/opt/bluetooth-test-tool` | 远端部署目录（必须为绝对路径） |
| `--base-url` | `BT_REMOTE_BASE_URL` | `http://127.0.0.1:<BT_LISTEN 端口或 18081>` | 远端健康检查与冒烟 URL |
| `--no-build` | — | 关闭 | 跳过 `docker compose build`（配合 `--up` 时执行 `up -d` 而不加 `--build`） |
| `--up` | — | 关闭 | 执行 `up -d`（或 `--no-build` 时 `up -d`），等待健康检查（最长 120 秒），并打印 `/api/v1/system` 摘要 |
| `--smoke` | — | 关闭 | 在 `--up` 之后运行远端 `scripts/smoke.sh`；必须与 `--up` 同时使用 |

未提供 `--password`/`--key` 时尝试 SSH agent 与默认密钥。脚本不会上传本地 `.env` 文件。

### 流程

```mermaid
sequenceDiagram
  participant W as 本地（Windows/Linux）
  participant R as 远端 Linux 主机
  W->>W: 打包源码（tar.gz，排除敏感与构建产物）
  W->>R: SSH 连接，mkdir <remote-dir>/.deploy
  W->>R: SFTP 上传 .deploy/source.tgz
  W->>R: 校验压缩包路径安全，清理 web/internal/cmd/scripts/deploy/docs，解压源码
  alt 远端没有 .env
    W->>R: 由 .env.example + 本地 BT_*/TZ 环境变量生成远端 .env（权限 600）
  else 远端已有 .env
    W->>R: 保留远端 .env
  end
  W->>R: 透传 BT_*/TZ 环境变量，执行 docker compose build / up -d --build
  W->>R: 轮询 http://127.0.0.1:<port>/api/v1/health
  W->>R: 可选：运行 scripts/smoke.sh
```

- 压缩包排除：隐藏目录/文件（`.git`、`.github`、`.env*` 等）、`node_modules`、`__pycache__`、顶层 `data/`、`dist/`、`bin/`、`runs/`、`internal/webui/dist`，以及 `.btsnoop`、`.cap`、`.pcap`、`.pcapng`、`.tar.gz`、`.log` 等文件。
- 远端解压前会检查归档成员路径，拒绝绝对路径与 `..`；解压以 `--no-same-owner --no-same-permissions` 进行，并恢复 `entrypoint.sh`、`scripts/*.sh`、`scripts/*.py` 的可执行位。
- 若未设置 `BT_REVISION`，脚本尝试用 `git rev-parse --short HEAD` 填充（非 git 目录时留空）。
- 远端生成的 `.env` 只在缺失时创建；已有 `.env` 不会被覆盖。可在本地导出 `BT_LISTEN`、`BT_API_TOKEN`、`BT_DEFAULT_ADAPTER`、`BT_ENABLE_CAPTURE` 等变量，脚本会转发到远端 compose 命令与 `.env` 生成；完整转发列表：`BT_GO_MIRROR`、`BT_NODE_MIRROR`、`BT_NPM_REGISTRY`、`BT_PIP_INDEX_URL`、`BT_UBUNTU_IMAGE`、`BT_GO_VERSION`、`BT_NODE_VERSION`、`BT_IMAGE`、`BT_VERSION`、`BT_REVISION`、`BT_SOURCE`、`BT_LISTEN`、`BT_API_TOKEN`、`BT_DATA_DIR`、`BT_EVIDENCE_DIR`、`BT_CAPTURES_DIR`、`BT_RUN_DIR`、`BT_HELPER`、`BT_HELPER_PYTHON`、`BT_ENABLE_CAPTURE`、`BT_DEFAULT_ADAPTER`、`TZ`。

### 示例

```powershell
# Windows PowerShell：密码仅放在环境变量中
pip install -r scripts/requirements.txt
$env:BT_REMOTE_HOST = "<host>"
$env:BT_REMOTE_USER = "<user>"
$env:BT_REMOTE_PASSWORD = "<password>"
$env:BT_LISTEN = "0.0.0.0:18081"
python scripts/deploy_to_remote.py --remote-dir /opt/bluetooth-test-tool --up --smoke
```

```bash
# Linux/macOS：SSH 密钥方式，使用占位路径
python3 scripts/deploy_to_remote.py \
  --host "<host>" --user "<user>" --key "~/.ssh/id_ed25519" \
  --remote-dir /home/<user>/workspace/Bluetooth_Projects/Bluetooth_Test_Tool \
  --up --smoke
```

> 凭据只从环境变量或命令行读取，不写入仓库、脚本或远端 `.env`；请避免在 shell 历史中留下明文密码，必要时使用 SSH 密钥或 agent。

## 健康验证与冒烟测试

```bash
# 本机/远端均可：健康检查
curl -fsS http://127.0.0.1:18081/api/v1/health

# 只读冒烟测试（不触发扫描、抓包或主动测试）
bash scripts/smoke.sh http://127.0.0.1:18081

# 启用令牌时
BT_API_TOKEN="<your-token>" bash scripts/smoke.sh http://127.0.0.1:18081
```

`scripts/smoke.sh` 检查：`GET /api/v1/health` 的 `status=="ok"`、`/api/v1/system`、`/api/v1/adapters`、`/api/v1/scan/latest`、`/api/v1/jobs` 返回 200 且为合法 JSON，以及前端首页包含 `Bluetooth Test Tool` 或 `id="app"`。

部署后建议再人工确认：

1. 打开控制台 → 「系统与工具链」：适配器列表出现目标 `hciN`、`helper.available=true`、`capture_available=true`（需要抓包时）、必需工具均可用。
2. 运行一次短扫描（3–8 秒）确认能发现设备。
3. 对授权目标执行一次 `inspect` 或只读测试，确认任务与证据目录生成、`verify` 通过。

## 日志、升级与回滚

### 查看日志与状态

```bash
docker compose -f deploy/docker/docker-compose.yml --env-file .env ps
docker compose -f deploy/docker/docker-compose.yml --env-file .env logs -f --tail 200 bluetooth-test-tool
docker logs --tail 100 bluetooth-test-tool
```

容器启动日志会打印监听地址、可见的宿主机蓝牙适配器与 `/run/dbus/system_bus_socket` 是否存在。

### 升级

1. 备份数据卷（见下）。
2. 在本地更新源码与文档（检查 `VERSION` / `.env` 中的 `BT_VERSION`、`BT_IMAGE`）。
3. 重新执行部署：`python3 scripts/deploy_to_remote.py --up --smoke` 或远端 `docker compose ... up -d --build` / `bash scripts/install.sh`。
4. 升级会重建容器；`bt-data` 卷中的证据与最近扫描保留，任务历史、适配器租约与运行中的任务会丢失（升级前确认没有运行中的任务）。

### 备份与回滚

```bash
# 备份命名卷 bt-data（使用临时容器打包）
docker run --rm -v bluetooth-test-tool_bt-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/bt-data-$(date +%Y%m%d).tgz -C /data .

# 恢复（先停止容器）
docker compose -f deploy/docker/docker-compose.yml --env-file .env down
docker run --rm -v bluetooth-test-tool_bt-data:/data -v "$PWD":/backup alpine \
  sh -c 'tar xzf /backup/bt-data-<date>.tgz -C /data'
docker compose -f deploy/docker/docker-compose.yml --env-file .env up -d
```

（卷名可能带 Compose 项目前缀，请先用 `docker volume ls` 确认；也可直接备份 `/data/evidence` 与 `/data/scans`。）

回滚方式：

- **源码回滚（远程部署）**：在本地检出上一个稳定标签/提交，重新运行 `deploy_to_remote.py --up --smoke`（脚本会用源码覆盖远端 `web`、`internal`、`cmd`、`scripts`、`deploy`、`docs`，保留远端 `.env`）。
- **镜像回滚**：若升级前已 `docker tag <旧镜像> bluetooth-test-tool:rollback`，将 `.env` 的 `BT_IMAGE` 指向旧标签，使用 `--no-build --up` 启动（或远端 `docker compose ... up -d --no-build`）。
- 数据回滚：停止容器后恢复备份的 `bt-data` 卷。注意新版可能改动了证据文件格式（当前 `schema_version: 1`），回滚到旧版前先确认兼容性。

## 故障排查

### 1. D-Bus socket 缺失

**现象**：容器日志出现 `WARNING: /run/dbus/system_bus_socket not found`；`GET /api/v1/adapters` 返回 `502`（helper 报 D-Bus/连接错误）或适配器列表为空；系统页 `helper` 可能可用但适配器查询失败。

**排查**：

```bash
# 宿主机
systemctl status bluetooth
ls -l /run/dbus/system_bus_socket
# 容器内确认挂载
docker exec bluetooth-test-tool ls -l /run/dbus/system_bus_socket
```

- 确认宿主机 `bluetoothd` 正在运行（`systemctl enable --now bluetooth`）。
- 确认 Compose 挂载了 `/run/dbus:/run/dbus` 且容器以 `privileged: true` 运行。
- 修改挂载或宿主机服务后执行 `docker compose ... up -d --force-recreate` 重建容器。
- 不要在容器内启动独立的 `bluetoothd`；本工具依赖宿主机 BlueZ。

### 2. 适配器缺失或不可用

**现象**：系统页与 `/api/v1/adapters` 看不到 `hciN`；测试请求返回 `400 adapter hci0 was not found` 或 `adapter hci0 is not powered`。

**排查**：

```bash
# 宿主机
rfkill list
bluetoothctl list
btmgmt info
lsusb
ls -l /sys/class/bluetooth/
# 必要时由宿主机管理员解除软阻塞/上电（不要依赖容器内操作）
rfkill unblock bluetooth
bluetoothctl power on
```

- 检查 USB 设备是否已插入并识别（`dmesg | tail`），Compose 是否挂载 `/dev/bus/usb:/dev/bus/usb`，容器是否 `privileged`。
- 驱动/固件问题在宿主机内核层解决；容器只共享内核，不能加载驱动。
- `hci0`/`hci1` 编号可能随重启或更换 USB 端口变化；结合 `address`、USB VID:PID 与版本识别，可用 `BT_DEFAULT_ADAPTER` 固定默认适配器。
- 确认适配器未被其它任务占用（`busy_by` 非空时返回 `409`），或在“任务中心”取消占用任务。
- `BT_DEFAULT_ADAPTER` 配置了不存在的适配器时，后端会在 `/adapters` 回退到推荐值/首个适配器。

### 3. btmon 抓包权限或可用性

**现象**：`GET /api/v1/system` 中 `capture_available=false`，`capture_error` 为 `btmon requires root/CAP_NET_ADMIN (container runs as root)`、`btmon not found on PATH` 或 `HCI capture disabled by BT_ENABLE_CAPTURE`；任务失败并提示 `btmon exited before capture started` / `HCI capture file was not produced`。

**处理**：

- 容器部署：确认 `privileged: true` 与 `BT_ENABLE_CAPTURE=true`；容器默认以 root 运行。
- 本地直接运行：使用 `sudo scripts/run.sh`，或为二进制/`btmon` 授予 `CAP_NET_ADMIN` 与 `CAP_NET_RAW`。
- 不要求抓包时可在 `.env` 设置 `BT_ENABLE_CAPTURE=false` 并重建容器；此时任务不生成 `capture.btsnoop`。
- 抓包文件是主机—控制器 HCI 视角，与空口抓包不同；若 `btmon` 启动后立即退出，查看任务日志中的 stderr 输出。

### 4. Python helper / venv / bleak 问题

**现象**：`GET /api/v1/system` 中 `helper.available=false` 且 `helper.error` 非空；扫描/识别返回 `502 Bluetooth helper is not installed`、`failed to run Bluetooth helper` 或 `No module named 'bleak'`/`dbus`。

**排查**：

```bash
docker exec bluetooth-test-tool /opt/bt-helper/venv/bin/python -c \
  "import importlib.metadata, dbus, bleak; print(importlib.metadata.version('bleak'))"
docker exec bluetooth-test-tool ls -l /opt/bt-helper/bt_helper.py /opt/bt-helper/venv/bin/python
```

- 容器内 helper 依赖 `python3-dbus`、`python3-gi`（apt 系统包）与 venv 中的 `bleak==3.0.2`；venv 通过 `--system-site-packages` 使用系统 dbus 绑定。
- 若镜像构建时 pip 下载失败，设置 `BT_PIP_INDEX_URL`（或 `--mirror cn`）后 `docker compose build --no-cache` 重新构建。
- 自定义 `BT_HELPER` / `BT_HELPER_PYTHON` 时确保路径存在且解释器可导入 `dbus` 与 `bleak`；非容器环境可使用系统 Python 安装 `python3-dbus`、`python3-gi` 与 `pip install bleak==3.0.2`。
- 测试语法：`python3 -m py_compile deploy/helper/bt_helper.py`。

### 5. 端口冲突（与 WiFi Test Tool 的 18080）

**现象**：`install.sh` 健康检查超时；容器日志出现 `bind: address already in use`；同一主机同时运行 WiFi Test Tool（默认 `18080`）。

**排查与处理**：

```bash
ss -ltnp | grep -E '18080|18081'
```

- 本工具默认端口为 `18081`，与 WiFi Test Tool 的 `18080` 不冲突；若自定义端口与其它服务冲突，修改 `.env` 中的 `BT_LISTEN` 或执行 `bash scripts/install.sh --port <port>` 后重建容器。
- `network_mode: host` 下不要同时再为容器配置 `ports:` 映射（Compose 中未配置）。
- 健康检查与远程部署的默认 URL 均从 `BT_LISTEN` 推导端口；修改端口后同步更新 `--base-url` 与 `smoke.sh` 的 URL 参数。

### 6. 其它常见问题

| 现象 | 可能原因与处理 |
| --- | --- |
| `smoke.sh` 返回 `401` | 已设置 `BT_API_TOKEN`，运行冒烟时需 `BT_API_TOKEN=<token> bash scripts/smoke.sh <url>` |
| 任务失败提示 `l2ping is not installed in this environment` | 运行时镜像缺少 `bluez`（提供 `l2ping`）；检查 `/api/v1/system` 工具列表并重建镜像 |
| `docker compose build` 下载 Node/Go/npm/pip 超时 | 使用 `--mirror cn` 或配置 `.env` 中四个镜像变量；检查宿主机网络与代理 |
| 远程部署 `SSH authentication failed` | 检查 `BT_REMOTE_USER`/密码/密钥权限；加密私钥设置 `BT_REMOTE_KEY_PASSPHRASE`，或使用 SSH agent |
| 远程部署健康检查失败 | 查看脚本打印的远端容器日志；核对远端端口占用、`.env` 中 `BT_LISTEN` 与 `--base-url` 是否一致 |
| 上传 BTSnoop 返回 `413` | 文件超过 64 MiB 限制；拆分抓包或使用离线方式分析 |
| `A task ... 409 adapter is busy` | 同一适配器正被扫描/识别/任务占用；等待完成或切换另一块空闲适配器 |
