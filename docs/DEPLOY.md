# Docker & Linux 部署手册

Bluetooth Test Tool 以**单个 Docker 容器**交付：Go 后端（内嵌 Vue 3 控制台）、Python helper（D-Bus + Bleak 3.0.2）与蓝牙/抓包工具链全部打包在一个镜像中；数据仅落在 `bt-data:/data` 命名卷，无数据库、无消息队列、无额外常驻服务。

本文覆盖容器参数与挂载原因、镜像内置工具链、`.env` 配置、国内镜像源、一键安装、手工 Compose、Windows→Linux 远程部署、升级/回滚、备份/恢复、部署后验证清单，以及**实战排障手册**。

> [!NOTE]
> **系统基线（如实说明）**：`deploy/docker/Dockerfile` 固定以 `ubuntu:24.04` 为基础镜像（可用 `BT_UBUNTU_IMAGE` 覆盖，但其它发行版未声明支持）；CI 在 GitHub Actions 的 `ubuntu-latest` 上运行，不固定具体 Ubuntu 小版本。宿主机经验证环境为 x86_64 Linux（Ubuntu 22.04/24.04），需 Docker 24+、Docker Compose v2、已运行的 `bluetoothd` 与未被 `rfkill` 阻塞的蓝牙适配器。宿主机内核、驱动与固件不由容器负责。

## 1. 单容器设计：Compose 参数与挂载原因

`deploy/docker/docker-compose.yml` 定义唯一服务 `bluetooth-test-tool`：

| 配置 | 值 | 为什么必须这样 |
| --- | --- | --- |
| 网络 | `network_mode: host` | 蓝牙适配器与 HCI socket 位于宿主机网络命名空间；`btmon`、`l2ping` 与 BlueZ/HCI 操作需要直接访问宿主机控制器。容器直接监听宿主机 `BT_LISTEN`（默认 `0.0.0.0:18081`），因此 Compose 中**没有也不能**再写 `ports:` 映射 |
| 权限 | `privileged: true` | `btmon` 需要 `CAP_NET_ADMIN` / `CAP_NET_RAW`，`l2ping` 与原始 HCI/L2CAP 操作需要原始套接字能力；容器内以 root 运行 |
| PID 1 | `init: true` | 正确转发信号并回收僵尸进程（helper、`btmon`、`sdptool`、`l2ping` 等子进程），避免容器退出后残留孤儿进程 |
| 卷 | `/dev:/dev` | **热插拔串口 OTA 嗅探器透传**：把宿主机 `/dev` 整体映射进容器，`/dev/ttyACM*`（Nordic nRF Sniffer `1915:522a` 等）与 `/dev/ttyUSB*`（Ubertooth One、TI Sniffle 等）插入后容器内立即可见，`tshark`/`python3-serial` 可直接访问；同时覆盖 `/dev/bus/usb` 下的 USB 适配器节点 |
| 卷 | `/dev/bus/usb:/dev/bus/usb` | 显式映射 USB 设备节点，供 BlueZ、`lsusb` 与 USB 蓝牙适配器/串口嗅探器使用（即使未整体映射 `/dev` 也保证适配器可用） |
| 卷 | `/run/dbus:/run/dbus` | 访问宿主机 system D-Bus socket（`/run/dbus/system_bus_socket`）与 `bluetoothd` 通信；容器内**不启动** `bluetoothd` |
| 卷 | `bt-data:/data`（命名卷） | 持久化扫描结果、证据运行目录（含 `capture.btsnoop`）与抓包目录；容器重建/升级不丢失 |
| 环境 | `BT_*` 与 `TZ` | 见第 3 节；`BT_EXTERNAL_ONLY=true` 默认忽略板载蓝牙，`BT_ENABLE_CAPTURE=true` 默认启用 `btmon` 抓包 |
| 重启策略 | `restart: unless-stopped` | 宿主机重启或进程异常退出后自动恢复 |
| 优雅停机 | `stop_grace_period: 25s` | 为 Go 进程的 `ShutdownGrace`（15 秒，HTTP 关闭与任务排空各自独立计时）留出窗口，随后 Docker 才发送 SIGKILL |
| 健康检查 | `curl http://127.0.0.1:<port>/api/v1/health`，端口从 `BT_LISTEN` 动态解析 | 间隔 15s、超时 5s、重试 5 次、启动宽限 10s；修改端口后无需改健康检查 |
| 日志 | `json-file`，单文件 20 MiB、保留 3 个 | 防止容器 stdout/stderr 日志无限增长 |

> [!WARNING]
> `/dev:/dev` 与 `privileged: true` 让容器拥有接近宿主机的设备与内核能力。本工具设计用于**隔离的授权实验室主机**；不要把 Docker socket、宿主机敏感目录或公网入口暴露给不可信用户。跨网访问请置于带认证与访问控制的反向代理之后，并按需设置 `BT_API_TOKEN`。

`entrypoint.sh` 仅做三件事：创建运行/数据目录；打印监听地址、`/sys/class/bluetooth` 中可见的 `hciN` 适配器、`/dev/ttyACM*` / `/dev/ttyUSB*` 串口设备、`/run/dbus/system_bus_socket` 是否存在与 `tshark` 版本；最后 `exec` Go 服务作为 PID 1 的替代。它**不修改**宿主机适配器状态、不执行 `rfkill unblock`、不重启 `bluetoothd`。

## 2. 镜像构建与内置工具链清单

镜像为三阶段构建（`deploy/docker/Dockerfile`）：

1. `web-builder`：`ubuntu:24.04` + Node 20.19.0（官方 tarball），`npm ci`/`npm install` 后 `npm run build` 生成 `web/dist`。
2. `go-builder`：`ubuntu:24.04` + Go 1.22.12（官方 tarball），复制前端产物到 `internal/webui/dist`，`CGO_ENABLED=0 go build` 生成静态二进制。
3. 运行时：`ubuntu:24.04` + 蓝牙/抓包/Python 工具链，创建 `/opt/bt-helper/venv`（`--system-site-packages`）并安装 `bleak==3.0.2`，复制 `bt_helper.py`、Go 二进制与 `entrypoint.sh`。

### 运行时镜像工具链清单

| 工具 / 包 | 来源 | 用途 |
| --- | --- | --- |
| `bluez`：`bluetoothctl`、`btmgmt`、`btmon`、`sdptool`、`l2ping`、`hcitool`、`hciconfig` | apt | 适配器管理、传输能力探测（`btmgmt info`）、SDP 识别、远端设备名查询（`hcitool`）、L2CAP Ping、主机—控制器 HCI 抓包 |
| `bluez-tools` | apt | BlueZ 辅助命令行工具 |
| `tshark`、`tcpdump` | apt | 抓包查看/转换与通用抓包；`tshark` 安装前通过 `debconf-set-selections` 预置 `wireshark-common/install-setuid=false`，避免构建时交互提示 |
| `python3`、`python3-venv` | apt | Python 运行时与 helper 虚拟环境 |
| `python3-dbus`、`python3-gi` | apt | Python helper 的 D-Bus/BlueZ 绑定；venv 通过 `--system-site-packages` 复用 |
| `python3-serial` | apt | 串口设备访问（`pyserial`，用于 `/dev/ttyACM*` 串口嗅探器等场景） |
| `bleak 3.0.2` | pip（venv） | BLE 扫描、GATT 识别/读写、连接周期与 Fixture 负载 |
| `usbutils`（`lsusb`） | apt | USB 设备排查（适配器、串口嗅探器 VID:PID） |
| `pciutils`（`lspci`） | apt | PCI 设备排查（识别板载/内置控制器与驱动） |
| `iproute2`、`procps`、`psmisc` | apt | `ip`、`ps`、`free`、`killall`/`pstree` 等进程与网络诊断 |
| `rfkill` | apt | 只读查看宿主机射频软/硬阻塞状态 |
| `jq`、`curl`、`ca-certificates` | apt | JSON 处理、健康检查与 HTTPS |
| Go 二进制 + 内嵌 Vue 3 前端 | 构建阶段 | `/usr/local/bin/bluetooth-test-tool`，同时提供 SPA 与 `/api/v1` |

运行环境默认 ENV：`BT_LISTEN=0.0.0.0:18081`、`BT_DATA_DIR=/data`、`BT_EVIDENCE_DIR=/data/evidence`、`BT_CAPTURES_DIR=/data/captures`、`BT_RUN_DIR=/run/bluetooth-test-tool`、`BT_HELPER=/opt/bt-helper/bt_helper.py`、`BT_HELPER_PYTHON=/opt/bt-helper/venv/bin/python`、`BT_ENABLE_CAPTURE=true`、`BT_EXTERNAL_ONLY=true`、`TZ=Asia/Shanghai`。

## 3. 配置：`.env` 逐步设置

模板见仓库根目录 [.env.example](../.env.example)。推荐流程：

```bash
cd /path/to/Bluetooth_Test_Tool
cp .env.example .env
chmod 600 .env          # 含 BT_API_TOKEN 时尤其重要；.env 已在 .gitignore 中排除
# 按需编辑端口、令牌、适配器选择、镜像源等
```

### 运行时变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `BT_LISTEN` | `0.0.0.0:18081` | 宿主机监听地址（`network_mode: host` 直接占用）；健康检查自动使用该端口，默认与 WiFi Test Tool 的 `18080` 区分 |
| `BT_API_TOKEN` | 空（不鉴权） | 可选 API 令牌；非空时除 `GET /api/v1/health` 外需携带 `Authorization: Bearer <token>` 或 `X-API-Key: <token>`，否则 `401` |
| `BT_DATA_DIR` | `/data` | 数据根目录（对应 `bt-data` 卷） |
| `BT_EVIDENCE_DIR` | `/data/evidence` | 证据运行目录 |
| `BT_CAPTURES_DIR` | `/data/captures` | 抓包目录（预留） |
| `BT_RUN_DIR` | `/run/bluetooth-test-tool` | 运行时目录（停止标记文件、上传临时文件） |
| `BT_HELPER` | `/opt/bt-helper/bt_helper.py` | Python 辅助脚本路径 |
| `BT_HELPER_PYTHON` | `/opt/bt-helper/venv/bin/python` | 辅助脚本解释器 |
| `BT_ENABLE_CAPTURE` | `true` | 任务期间是否执行 `btmon -i <adapter> -w capture.btsnoop`；`0/false/no/off` 关闭。`btmon` 缺失、无权限或启动即退出时自动降级为无抓包模式继续任务 |
| `BT_EXTERNAL_ONLY` | `true` | 默认仅使用外置可插拔 USB Dongle，自动忽略主机板载/内置蓝牙（在内置页面与 `ignored_internal` 中透明展示）；设 `false` 可包含内置蓝牙 |
| `BT_DEFAULT_ADAPTER` | 空（自动） | 可选默认适配器（如 `hci1`）。留空时后端按传输能力自动推荐：BT 5.x 双模卡作主测卡、BLE-only（Zephyr `hci_usb`）作 Fixture 承载卡 |
| `TZ` | `Asia/Shanghai` | 容器时区 |

### 镜像 / 构建变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `BT_IMAGE` | `bluetooth-test-tool:0.1.0` | 构建/运行镜像名 |
| `BT_VERSION` / `BT_REVISION` / `BT_SOURCE` | `0.1.0` / `unknown` / 仓库地址 | 写入镜像 OCI 标签 |
| `BT_UBUNTU_IMAGE` | `ubuntu:24.04` | 基础镜像（三阶段共用） |
| `BT_GO_VERSION` / `BT_NODE_VERSION` | `1.22.12` / `20.19.0` | 构建工具链版本 |
| `BT_GO_MIRROR` | `https://go.dev/dl` | Go tarball 下载源 |
| `BT_NODE_MIRROR` | `https://nodejs.org/dist` | Node tarball 下载源 |
| `BT_NPM_REGISTRY` | `https://registry.npmjs.org` | npm registry |
| `BT_PIP_INDEX_URL` | `https://pypi.org/simple` | pip 索引（安装 `bleak`） |

### 国内镜像源

在 `.env` 中设置（或使用 `bash scripts/install.sh --mirror cn` 自动写入）：

```ini
BT_GO_MIRROR=https://mirrors.aliyun.com/golang
BT_NODE_MIRROR=https://npmmirror.com/mirrors/node
BT_NPM_REGISTRY=https://registry.npmmirror.com
BT_PIP_INDEX_URL=https://pypi.tuna.tsinghua.edu.cn/simple
```

修改镜像源后需要重新构建镜像：`bash scripts/install.sh` 或 `docker compose ... build --no-cache`。

## 4. 部署方式

### 4.1 一键安装：`scripts/install.sh`

```bash
bash scripts/install.sh
bash scripts/install.sh --mirror cn --port 18081 --token "<strong-random-token>"
```

| 选项 | 说明 |
| --- | --- |
| `--mirror cn\|official` | 在 `.env` 写入国内镜像（阿里云 Go、npmmirror Node/npm、清华 PyPI）或官方源 |
| `--port <1-65535>` | 写入 `BT_LISTEN=0.0.0.0:<port>` |
| `--token <secret>` | 写入 `BT_API_TOKEN=<secret>`（共享内网建议设置） |
| `--no-smoke` | 启动后跳过 `scripts/smoke.sh` |
| `--force-env` | 用 `.env.example` 覆盖已有 `.env` |
| `-h` / `--help` | 显示帮助 |

脚本流程：

1. 检查 `docker`、`docker compose` 与 Docker daemon 可用性。
2. 尽力检查宿主机 `/sys/class/bluetooth` 适配器与 `/run/dbus/system_bus_socket`，仅打印提示与警告。
3. 若 `.env` 不存在或指定 `--force-env`，从 `.env.example` 生成并 `chmod 600`；否则保留现有 `.env`。
4. 按选项改写 `.env` 中的镜像源、端口与令牌（转义安全，不经过 shell 插值）。
5. 执行 `docker compose -f deploy/docker/docker-compose.yml --env-file .env up -d --build`。
6. 轮询 `http://127.0.0.1:<port>/api/v1/health`（最多 45 次，每次 curl 超时 3 秒、间隔 2 秒）；失败时打印最近 80 行容器日志并退出。
7. 默认运行 `scripts/smoke.sh`（如配置了 `BT_API_TOKEN` 会自动带上）；打印访问地址与常用命令。

### 4.2 手工 Docker Compose

```bash
git clone https://github.com/addxemmm/Bluetooth_Test_Tool.git
cd Bluetooth_Test_Tool
cp .env.example .env
# 可选：编辑 .env

# 单命令构建并启动
docker compose -f deploy/docker/docker-compose.yml --env-file .env up -d --build

# 查看状态与日志
docker compose -f deploy/docker/docker-compose.yml --env-file .env ps
docker compose -f deploy/docker/docker-compose.yml --env-file .env logs -f --tail 200 bluetooth-test-tool

# 访问控制台
# http://<host>:18081
```

`network_mode: host` 下不要为容器再配置 `ports:` 映射；修改 `BT_LISTEN` 后健康检查与访问 URL 自动使用新端口。

### 4.3 远程部署：Windows 源码/文档 → Linux Docker 主机

`scripts/deploy_to_remote.py` 通过 SSH/SFTP 将本地源码同步到远端 Linux Docker 主机，在远端构建并启动容器。先安装依赖：`pip install -r scripts/requirements.txt`（`paramiko>=3.4`）。

| 选项 | 环境变量 | 默认 | 说明 |
| --- | --- | --- | --- |
| `--host` | `BT_REMOTE_HOST` | 必填 | 远端 SSH 主机 |
| `--port` | `BT_REMOTE_PORT` | `22` | SSH 端口 |
| `--user` | `BT_REMOTE_USER` | 必填 | SSH 用户 |
| `--password` | `BT_REMOTE_PASSWORD` | 空 | SSH 密码；提供后禁用 key/agent |
| `--key` | `BT_REMOTE_KEY` | 空 | SSH 私钥路径（Ed25519/RSA/ECDSA）；加密私钥需 `BT_REMOTE_KEY_PASSPHRASE` |
| `--known-hosts` | `BT_REMOTE_KNOWN_HOSTS` | 空 | 启用严格主机密钥校验（系统 known_hosts + 该文件）；省略时接受未知主机密钥 |
| `--remote-dir` | `BT_REMOTE_DIR` | `/opt/bluetooth-test-tool` | 远端部署目录（必须为绝对路径） |
| `--base-url` | `BT_REMOTE_BASE_URL` | `http://127.0.0.1:<BT_LISTEN 端口或 18081>` | 远端健康检查与冒烟 URL |
| `--no-build` | — | 关闭 | 跳过镜像构建；与 `--up` 合用时执行 `up -d` 而不加 `--build` |
| `--up` | — | 关闭 | 启动容器并等待健康检查（最长 120 秒），打印 `/api/v1/system` 摘要 |
| `--smoke` | — | 关闭 | 在 `--up` 之后运行远端 `scripts/smoke.sh`；必须与 `--up` 同时使用 |

示例：

```powershell
# Windows PowerShell：凭据只从环境变量读取，不写入仓库
pip install -r scripts/requirements.txt
$env:BT_REMOTE_HOST = "<host>"
$env:BT_REMOTE_USER = "<user>"
$env:BT_REMOTE_PASSWORD = "<password>"
$env:BT_LISTEN = "0.0.0.0:18081"
python scripts/deploy_to_remote.py --remote-dir /opt/bluetooth-test-tool --up --smoke
```

```bash
# Linux/macOS：SSH 密钥方式
python3 scripts/deploy_to_remote.py \
  --host "<host>" --user "<user>" --key "~/.ssh/id_ed25519" \
  --remote-dir /opt/bluetooth-test-tool \
  --up --smoke
```

行为要点：

- 上传压缩源码时排除 `.git`、`.github`、`.env*`、`node_modules`、`data/`、`internal/webui/dist`、`.btsnoop`/`.pcap*`/`.log` 等；不会上传本地 `.env`。
- 远端解压前校验归档成员路径，拒绝绝对路径与 `..`；保留远端已有 `.env`，仅在缺失时由 `.env.example` + 本地转发的 `BT_*`/`TZ` 生成（权限 `600`）。
- 转发的环境变量：`BT_GO_MIRROR`、`BT_NODE_MIRROR`、`BT_NPM_REGISTRY`、`BT_PIP_INDEX_URL`、`BT_UBUNTU_IMAGE`、`BT_GO_VERSION`、`BT_NODE_VERSION`、`BT_IMAGE`、`BT_VERSION`、`BT_REVISION`、`BT_SOURCE`、`BT_LISTEN`、`BT_API_TOKEN`、`BT_DATA_DIR`、`BT_EVIDENCE_DIR`、`BT_CAPTURES_DIR`、`BT_RUN_DIR`、`BT_HELPER`、`BT_HELPER_PYTHON`、`BT_ENABLE_CAPTURE`、`BT_EXTERNAL_ONLY`、`BT_DEFAULT_ADAPTER`、`TZ`。
- 凭据只从环境变量或命令行读取，不写入仓库、脚本或远端 `.env`；避免在 shell 历史中留下明文密码。

## 5. 部署后验证清单

```bash
# 1) 健康检查
curl -fsS http://127.0.0.1:18081/api/v1/health

# 2) 只读冒烟测试（不触发扫描、抓包或主动测试）
bash scripts/smoke.sh http://127.0.0.1:18081
BT_API_TOKEN="<your-token>" bash scripts/smoke.sh http://127.0.0.1:18081   # 启用令牌时
```

`scripts/smoke.sh` 检查：`GET /api/v1/health` 的 `status=="ok"`；`/api/v1/system`、`/api/v1/adapters`、`/api/v1/scan/latest`、`/api/v1/jobs`、`/api/v1/runs`、`/api/v1/fixture` 返回 `200` 且为合法 JSON；前端首页包含 `Bluetooth Test Tool` 或 `id="app"`。

逐项人工确认清单：

- [ ] 容器日志（`docker logs --tail 100 bluetooth-test-tool`）显示监听地址、可见 `hciN` 适配器、D-Bus socket 找到；如插入了串口嗅探器，日志列出 `/dev/ttyACM*`/`/dev/ttyUSB*` 且 `tshark --version` 有输出。
- [ ] 打开控制台 →「系统与工具链」：`/api/v1/system` 中 `external_only=true`、`adapters` 含目标 `hciN`、`powered=true`、`transport_mode`/`detected_role` 符合预期；板载蓝牙在 `ignored_internal` 中；`helper.available=true`、`bleak` 版本 `3.0.2`；`capture_available=true`（需要抓包时）；`tools` 中 `tshark` 等可选工具可用。
- [ ] `sniffers` 字段为 `[]` 或列出已插入的串口 OTA 嗅探器（如 `kind=nrf-sniffer-ble`、`ports=["/dev/ttyACM0","/dev/ttyACM1"]`）。
- [ ] `capabilities.features` 中 `scan-both`、`ble-fixture`、`ble-fixture-loopback`、`hci-capture` 与 8 个用例的 `status` 符合当前硬件拓扑；`recommended_adapter` 指向预期主测卡。
- [ ] 在「扫描与识别」执行一次 3–8 秒短扫描，能发现附近设备并持久化到 `/api/v1/scan/latest`。
- [ ] 对授权目标执行一次 `inspect` 或只读测试：任务完成、`/data/evidence/<run_id>/` 生成、`POST /api/v1/runs/<id>/verify` 返回 `ok: true`。
- [ ] 如部署了 BLE Fixture 闭环（L2 套件）：启动内置 Fixture 后另一只适配器可扫描并看到 `BTFixture`。

## 6. 日志、升级、回滚、备份与恢复

### 日志与启停

```bash
COMPOSE="docker compose -f deploy/docker/docker-compose.yml --env-file .env"
$COMPOSE ps
$COMPOSE logs -f --tail 200 bluetooth-test-tool
docker logs --tail 100 bluetooth-test-tool
$COMPOSE restart bluetooth-test-tool          # 重启（保留 bt-data 卷）
$COMPOSE down                                # 停止并删除容器，保留 bt-data 卷
$COMPOSE down -v                             # 停止并删除容器与 bt-data 卷（数据会丢失）
```

### 升级

1. 确认没有运行中的任务（`/api/v1/jobs`），并备份数据卷。
2. 更新源码、文档与 `VERSION` / `.env` 中的 `BT_VERSION`、`BT_IMAGE`。
3. 重新部署：`python3 scripts/deploy_to_remote.py --up --smoke`、`bash scripts/install.sh`，或远端 `$COMPOSE up -d --build`。
4. 升级会重建容器；`bt-data` 卷中的证据与最近扫描保留，任务历史、适配器租约与运行中的任务会丢失。

### 回滚

- **源码回滚（远程部署）**：在本地检出上一个稳定标签/提交，重新运行 `deploy_to_remote.py --up --smoke`（脚本覆盖远端 `web`、`internal`、`cmd`、`scripts`、`deploy`、`docs`，保留远端 `.env`）。
- **镜像回滚**：升级前先 `docker tag <旧镜像> bluetooth-test-tool:rollback`；将 `.env` 的 `BT_IMAGE` 指向旧标签，执行 `$COMPOSE up -d --no-build`（或 `deploy_to_remote.py --no-build --up`）。
- **数据回滚**：停止容器后恢复备份的 `bt-data` 卷。证据 schema 当前为 `schema_version: 1`，跨版本回滚前先确认兼容性。

### 备份与恢复 `bt-data`

```bash
# 备份命名卷 bt-data（Compose 项目名 bluetooth-test-tool，卷名默认带项目前缀）
docker volume ls | grep bt-data
docker run --rm -v bluetooth-test-tool_bt-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/bt-data-$(date +%Y%m%d).tgz -C /data .

# 恢复（先停止容器）
$COMPOSE down
docker run --rm -v bluetooth-test-tool_bt-data:/data -v "$PWD":/backup alpine \
  sh -c 'tar xzf /backup/bt-data-<date>.tgz -C /data'
$COMPOSE up -d
```

（卷名以 `docker volume ls` 实际输出为准；也可直接备份 `/data/evidence` 与 `/data/scans`。）

## 7. 实战排障手册（Troubleshooting）

### 7.1 宿主机板载蓝牙没有出现在适配器列表

**现象**：宿主机 `bluetoothctl list` 有 `hci0`，但控制台/`GET /api/v1/adapters` 的 `adapters` 为空或只有外置卡；系统页/`ignored_internal` 中看到该控制器，`capabilities.summary` 提示“仅检测到 N 个主机内置蓝牙控制器，已按仅外置模式自动忽略”。

**原因与处理**：

- 这是 `BT_EXTERNAL_ONLY=true` 的**预期行为**：后端按 sysfs 位置（USB `removable=fixed` 或非 USB 总线/PCI/SDIO/UART/ACPI）把板载控制器标记为 `location=internal` 并忽略。
- 正确做法：插入外置可插拔 USB 蓝牙 Dongle（推荐 Realtek RTL8761B/BW 双模卡）。插入后刷新 `/api/v1/adapters`，确认其 `location=external`、`external=true`。
- 仅当确实要用板载蓝牙测试时：`.env` 设置 `BT_EXTERNAL_ONLY=false`，执行 `$COMPOSE up -d --force-recreate`。注意板载蓝牙往往同时是宿主机桌面/键鼠连接通道，请谨慎。

### 7.2 纯 BLE 适配器在 BR/EDR 测试上返回 `400`

**现象**：对 `hciN`（如 Zephyr `hci_usb` 固件下的 nRF52840）调用 `POST /api/v1/tests/br-sdp`、`br-channel`、`l2ping`，或 `POST /api/v1/scan`（`transport=bredr` / `both`）、`POST /api/v1/inspect`（`bredr`）返回 `400`，消息类似 `adapter hci1 (ble-only) does not support BR/EDR; choose a dual-mode or BR/EDR adapter` / `is not dual-mode; choose transport=le or pick a dual-mode adapter`。

**原因与处理**：

- 这是**预期的能力门控**：`transport_mode=ble-only` 的控制器没有经典蓝牙基带，不能跑 BR/EDR 用例或双模扫描。
- 换用双模卡（`transport_mode=dual`）或 BR/EDR 卡执行 BR/EDR 用例；对纯 BLE 卡只使用 `scan transport=le`、`inspect transport=le` 与 BLE 用例/内置 Fixture。
- 检查 `GET /api/v1/adapters` 的 `transport_mode`、`supports_bredr`、`supports_le` 与 `capabilities.features` 的 `eligible_adapters` / `recommended_adapter`；也可在 `GET /api/v1/system` 的 `tools` 与 `btmgmt info` 确认。

### 7.3 第三方 nRF52840 枚举为 `hciN` 且 Fixture ready，但 `btmon` 看不到任何 TX/RX 广播

**现象**：红色/第三方 nRF52840 Dongle 刷了 Zephyr `hci_usb` 后，`lsusb` 看到 `2fe3:000b`，`/api/v1/adapters` 中为 `ble-only`，内置 Fixture 启动到 `fixture_ready` 并显示目标地址；但另一只适配器扫描不到设备，或运行期间 `capture.btsnoop` / `btmon` 中 0 条 LE Advertising Report、0 TX/RX 广播包。

**根因**：**LFCLK（32.768 kHz 低频时钟）晶振失配**。第三方 nRF52840 板通常没有外部 32.768 kHz 晶振，而 Zephyr 默认/板级配置可能仍选择外部 XTAL 作为蓝牙控制器低频时钟，导致空口定时不成立（控制器自身能枚举、能响应 HCI，但射频没有有效广播/扫描）。

**处理**：

1. 在 Zephyr `hci_usb` 构建中覆盖低频时钟源为内部 RC：
   ```
   CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y
   # 可选：提高 RC 校准精度（不同 Zephyr 版本取值范围 0–2）
   CONFIG_CLOCK_CONTROL_NRF_K32SRC_ACCURACY=2
   ```
   具体 `prj.conf`/overlay 片段、`west build` 与 DFU 刷写步骤见 [HARDWARE.md](HARDWARE.md) 的「Zephyr `hci_usb` 编译与刷机配方」章节。
2. 重新进入 DFU Bootloader（复位键，红灯呼吸）并用 `nrfutil` 或 nRF Connect Programmer 刷入新固件。
3. 重新枚举后验证：`GET /api/v1/adapters` 中该卡 `transport_mode=ble-only`、`detected_role=ble-fixture-host`；用另一只适配器扫描应能看到 `BTFixture`，`btmon` 中应出现 LE Advertising Report 与 ACL/ATT 流量。
4. 物理层配合：两块 dongle 不要紧贴同一组 USB 口，使用 20–50 cm USB 2.0 延长线拉开天线间距，降低 2.4 GHz 干扰导致的建链超时。

> 官方 `nRF52840 Dongle`（PCA10059，蓝色）带外部 32.768 kHz 晶振，使用官方板级目标时无需 RC 覆盖；若仍有问题先确认刷入的确实是 Zephyr `hci_usb` 而非 `nRF52 Connectivity`。

### 7.4 蓝色 nRF52840 Sniffer（`1915:522a`）的 `/dev/ttyACM0`、`/dev/ttyACM1` 与容器内 `tshark`

**现象/用法**：蓝色 nRF52840 刷入 Nordic `nRF Sniffer for Bluetooth LE` 后插入宿主机，`lsusb` 显示 `1915:522a`；Linux 下会枚举出两个 CDC ACM 串口（通常为 `/dev/ttyACM0` 与 `/dev/ttyACM1`，分别用于控制与抓包数据，编号以实际为准）。它**不会**出现在 `adapters`（不是 `hciN`），而是在 `GET /api/v1/adapters` 与 `GET /api/v1/system` 的 `sniffers` 中显示：

```json
{
  "kind": "nrf-sniffer-ble",
  "name": "Nordic nRF Sniffer for Bluetooth LE",
  "vid": "1915",
  "pid": "522a",
  "ports": ["/dev/ttyACM0", "/dev/ttyACM1"],
  "note_zh": "...",
  "note_en": "..."
}
```

**排查与使用**：

```bash
# 宿主机确认设备与串口
lsusb | grep -i 1915:522a
ls -l /dev/ttyACM*
dmesg | tail -20

# 容器内确认 /dev:/dev 已透传（应看到相同 ttyACM 节点）
docker exec bluetooth-test-tool ls -l /dev/ttyACM*
docker exec bluetooth-test-tool tshark -D            # 列出 tshark 可用接口
docker exec bluetooth-test-tool tshark --version | head -1
```

- Compose 已挂载 `/dev:/dev`，所以**热插拔**的 `/dev/ttyACM*` 在容器内立即可见，无需重建容器；若不可见，检查是否覆盖了 Compose 挂载或容器未以 `privileged: true` 运行。
- Nordic nRF Sniffer 使用专有串口协议，Wireshark 通过 extcap（`nrf_sniffer_ble.py`）驱动；镜像内置 `tshark` 与 `python3-serial` 用于抓包查看/转换与串口访问，但**不捆绑 Nordic extcap 插件**。要在容器内直接使用该嗅探器，请挂载/安装对应的 Nordic extcap；否则可在宿主机 Wireshark 中用同一设备抓包，再把 pcapng 导入本项目分析（注意本项目内置解析器面向 `.btsnoop`，外部 pcapng 需先用 `tshark -F btsnoop` 等转换）。
- `sniffers` 中还应能识别 Ubertooth One（`1d50:6002`）与 TI CC1352/CC2652 Sniffle（`0451` 或 product 含 `sniffle`）；它们同样只做旁路抓包，不能当 `hciN` 使用。
- 若 `ports` 为空，通常是宿主机缺少 `cdc_acm` 驱动、USB 被其他进程占用（ModemManager/brltty），或设备未刷 Sniffer 固件；用 `sudo dmesg` 确认。

### 7.5 Android/MIUI 目标 `l2ping` 丢包 100%，但 ACL 连接成功

**现象**：`l2ping` 任务 `status=completed`，`metrics.replies_received=0`、`loss_pct=100`，发现 `L2PING-NO-REPLY`；同时目标可被发现/配对，`btmon` 中能看到 ACL 连接建立成功。

**原因**：很多 Android/MIUI 蓝牙协议栈**忽略 L2CAP Echo 请求**（不回显），这属于目标协议栈行为，不代表链路不可达，也不代表目标存在 DoS。

**处理与验证**：

- 使用 `br-channel`（向 SDP PSM 1 建立/保持/关闭 L2CAP 信道）或 `br-sdp`（SDP ServiceSearch）验证 BR/EDR 可达性与服务发现，而不是依赖 `l2ping` 作为唯一连通性判据。
- 执行 `POST /api/v1/inspect`（`transport=bredr`）查看 SDP 服务枚举与远端设备名（best-effort `hcitool` 查询）；或从 `/runs/<id>/files/capture.btsnoop` 与 `analysis/btsnoop` 确认 ACL 建链与 SDP/L2CAP 请求响应。
- 报告与判读中不要把 `l2ping` 100% 丢包直接写成“目标不可达/被拒绝服务”；在证据解释中注明目标可能忽略 L2CAP Echo。

### 7.6 `btmon` 抓包不可用 / 权限问题（自动降级）

**现象**：`GET /api/v1/system` 中 `capture_available=false`，`capture_error` 为 `HCI capture disabled by BT_ENABLE_CAPTURE`、`btmon not found on PATH` 或 `btmon requires root/CAP_NET_ADMIN (container runs as root)`；任务仍返回 `202` 并完成，但结果中没有 `capture.btsnoop`，`interpretation` 中包含“HCI 抓包未启用或不可用（…），本次任务已降级为无抓包模式继续执行。”；任务日志有 `[capture] ...`。

**处理**：

- 容器部署：确认 `privileged: true`（或至少具备 `CAP_NET_ADMIN`/`CAP_NET_RAW`）、镜像内置 `btmon`（`docker exec bluetooth-test-tool which btmon`）、`.env` 中 `BT_ENABLE_CAPTURE=true`。
- 本地直接运行：使用 `sudo scripts/run.sh`，或为二进制/`btmon` 授予相应 capability。
- 若 `btmon` 启动后立即退出（如被其它抓包进程占用、权限被拒绝），`startHCICapture` 会在 250 ms 宽限期内判定启动失败并降级；查看任务日志中的 stderr。
- 若 `btmon` 成功启动但在任务结束时未产出有效文件（大小 < 16 字节或缺失），该次运行会被标记为 `failed`（这是启动后的落盘失败，与启动前降级不同）；检查磁盘空间与任务日志。
- 不要求抓包时设置 `BT_ENABLE_CAPTURE=false` 并重建容器，任务不再启动 `btmon`。

### 7.7 容器日志、停止/重启与清理孤儿进程

```bash
COMPOSE="docker compose -f deploy/docker/docker-compose.yml --env-file .env"

# 查看容器状态、最近日志、实时日志
$COMPOSE ps
docker ps -a --filter name=bluetooth-test-tool
docker logs --tail 200 bluetooth-test-tool
$COMPOSE logs -f --tail 100 bluetooth-test-tool

# 优雅重启 / 强制重建
$COMPOSE restart bluetooth-test-tool
$COMPOSE up -d --force-recreate

# 停止（保留数据卷）与彻底清理
$COMPOSE down
$COMPOSE down -v
```

**清理孤儿 helper / `btmon` / `l2ping` 进程**：

- 正常情况下，Go 父进程退出时 helper 通过 `--parent-pid` 检测到父进程消失后自行退出，`btmon` 由任务结束时 SIGINT/SIGKILL 停止，`init: true` 回收僵尸进程。
- 异常情况下（容器被 SIGKILL、升级中断）可在容器内检查并清理：
  ```bash
  docker exec bluetooth-test-tool ps -ef | grep -E 'bt_helper|btmon|l2ping|sdptool'
  docker exec bluetooth-test-tool pkill -f 'bt_helper.py|btmon|l2ping' || true
  docker exec bluetooth-test-tool ls -l /run/bluetooth-test-tool   # 残留 *.stop 文件可删除
  ```
- 清理后重启容器以重置内存态适配器租约（租约仅存于进程内存，`restart`/重建即清空）。

### 7.8 其它常见问题

| 现象 | 可能原因与处理 |
| --- | --- |
| 容器日志 `WARNING: /run/dbus/system_bus_socket not found`；`/adapters` 返回 `502` | 宿主机 `bluetoothd` 未运行或 `/run/dbus` 未挂载。在宿主机执行 `systemctl enable --now bluetooth`，确认 Compose 挂载 `/run/dbus:/run/dbus` 后 `up -d --force-recreate`。容器内不要启动独立 `bluetoothd` |
| `smoke.sh` 返回 `401` | 已设置 `BT_API_TOKEN`；用 `BT_API_TOKEN=<token> bash scripts/smoke.sh <url>` |
| `docker compose build` 下载 Node/Go/npm/pip 超时 | 使用 `--mirror cn` 或配置 `.env` 中四个镜像变量后 `build --no-cache` |
| 远程部署 `SSH authentication failed` | 检查 `BT_REMOTE_USER`/密码/密钥权限；加密私钥设置 `BT_REMOTE_KEY_PASSPHRASE` 或使用 SSH agent |
| 远程部署健康检查失败 | 查看脚本打印的远端容器日志；核对远端端口占用、`.env` 的 `BT_LISTEN` 与 `--base-url` 是否一致 |
| `400 adapter hciN was not found` / `is not powered` | 适配器不存在或被 `BT_EXTERNAL_ONLY=true` 忽略；检查 `GET /api/v1/adapters` 与 `ignored_internal`；在宿主机 `bluetoothctl power on` 或执行一次扫描触发按需上电 |
| `409 adapter is busy` | 同一适配器正被扫描/识别/任务/Fixture 占用；等待完成、取消占用任务或切换空闲适配器 |
| 启动 Fixture 返回 `400 ... does not support BLE peripheral/advertising` | 所选适配器不支持 BLE 外设/广播；改用 Zephyr `hci_usb` 的 nRF52840（`detected_role=ble-fixture-host`）或支持广播的双模卡 |
| `helper.available=false` / `No module named 'bleak'` | 检查 `docker exec bluetooth-test-tool /opt/bt-helper/venv/bin/python -c "import dbus, bleak; print(bleak.__version__)"`；构建时 pip 失败请配置 `BT_PIP_INDEX_URL` 后重建 |
| 上传 BTSnoop 返回 `413` | 文件超过 64 MiB 限制；拆分抓包或离线分析 |
| 端口冲突 / 容器启动后立即退出 | `ss -ltnp \| grep 18081`；修改 `.env` 的 `BT_LISTEN` 或 `--port`，`restart` 后重跑冒烟；与 WiFi Test Tool 的 `18080` 默认不冲突 |
