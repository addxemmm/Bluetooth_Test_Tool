# 脚本索引（`scripts/`）

| 脚本 | 适用系统 | 用途 | 常用示例 |
| --- | --- | --- | --- |
| `install.sh` | Linux | 一键 Docker 部署与启动（自动检查环境、生成 `.env`、构建启动并跑冒烟） | `bash scripts/install.sh --mirror cn --port 18081` |
| `doctor.sh` | Linux | 部署前只读体检：Docker、D-Bus、`bluetoothd`、`rfkill`、`hciN`、串口 Sniffer 与端口 | `bash scripts/doctor.sh 18081` |
| `smoke.sh` | Linux / macOS / WSL | 只读 API 与前端冒烟校验（不触发射频扫描或主动测试） | `bash scripts/smoke.sh http://127.0.0.1:18081` |
| `build.sh` | Linux / macOS / WSL | 本地构建 Vue 前端、内嵌至 `internal/webui/dist` 并编译 Go 二进制 | `bash scripts/build.sh` |
| `run.sh` | Linux | 在宿主机直接运行（非 Docker，需 root 或 `CAP_NET_ADMIN`/`CAP_NET_RAW`） | `sudo bash scripts/run.sh --no-build` |
| `check.sh` | Linux / macOS / WSL | 本地统一质量检查（`gofmt`、`go vet`、`go test -race`、`py_compile`、`bash -n`、前端构建） | `bash scripts/check.sh` |
| `deploy_to_remote.py` | 跨平台（含 Windows） | 通过 SSH/SFTP 将源码同步至远端 Linux Docker 主机并启动/冒烟 | `python scripts/deploy_to_remote.py --up --smoke` |
| `requirements.txt` | 跨平台 | `deploy_to_remote.py` 的 Python 依赖（`paramiko>=3.4`） | `pip install -r scripts/requirements.txt` |

> 所有脚本均不硬编码凭证或私有地址；远程部署凭证仅通过命令行参数或环境变量（`BT_REMOTE_*`）传入。
