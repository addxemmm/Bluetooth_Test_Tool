# 贡献指南

欢迎通过 Issue 与 Pull Request 参与 Bluetooth Test Tool 的改进。提交前请先阅读 [README.md](README.md)、[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) 与 [docs/SECURITY.md](docs/SECURITY.md)。

## 开发约定

- **Go 后端仅使用标准库**（`go.mod` 零第三方依赖）；外部命令通过 `internal/sysop` 以参数数组执行，禁止 shell 拼接。
- **输入有界**：新增或修改测试用例必须在请求归一化中给出默认值与上下界，并在 helper 侧做防御性校验；写入类操作必须要求显式确认字段。
- **适配器租约**：任何使用适配器的操作必须通过 `bluetooth.Manager` 获取/释放租约，不得绕过租约启动任务。
- **证据封装**：任务须创建独立运行目录并在结束时写入 `result.json`、`report.md` 与 `manifest.json`；运行 ID 与文件名使用白名单/严格正则，禁止路径穿越。
- **Helper 协议**：`deploy/helper/bt_helper.py` 的 stdout 只输出 JSON（同步单文档或流式逐行事件），日志写 stderr；流式负载必须输出 `worker_start`/`worker_end` 并遵循退出码约定（0/2/130/1）。
- **前端**：所有请求通过 `web/src/api.js`；界面文案使用 `web/src/i18n.js` 的 `L(zh, en)` 提供中英文；新增视图在 `web/src/router.js` 注册。
- **文档**：接口、默认值、状态码或限制发生变化时同步更新 `docs/` 下对应文档；示例使用 `<host>`、`<user>`、`AA:BB:CC:DD:EE:FF` 等占位符。

## 测试与检查

提交前运行：

```bash
make check        # gofmt 检查 + go vet + go test -race -count=1 ./... + 前端构建
# 或分步
make fmt-check
make vet
make test
make web
python3 -m py_compile deploy/helper/bt_helper.py
```

- **单元测试与 API 测试不依赖蓝牙硬件**：使用 `internal/testutil.FakeRunner` 模拟 helper、`sdptool`、`btmon`、`l2ping` 输出。CI 同样不访问蓝牙硬件、不启动容器、不运行真实扫描或抓包。
- 新测试需确定性、隔离（使用 `t.TempDir()`）、可并发（`-race` 通过），并捕获用户可见的错误行为；不要依赖真实时间/随机 ID 或外部网络。
- 涉及真实蓝牙行为的改动，请在授权的实验环境手工验证扫描、识别、任务、抓包与 `verify`，并在 PR 描述中说明验证范围与硬件/固件环境（使用脱敏信息）。

## 禁止提交的内容

- `.env` / `.env.*`（`.env.example` 除外）、`data/`、`runs/`、`*.btsnoop`、`*.pcap*`、`*.log`；
- 构建产物 `bin/`、`web/dist/`、`web/node_modules/`、`internal/webui/dist`（`.gitkeep` 除外）；
- 真实凭证、API 令牌、SSH 密码/密钥、私有 IP、设备 MAC、个人主机名或未脱敏证据数据。

以上文件/模式均已在 `.gitignore` 中排除。若怀疑凭证已进入历史，请立即轮换并通过 [SECURITY.md](SECURITY.md) 私下联系维护者。

## Pull Request

- 保持变更聚焦，说明动机、行为变化与测试方式；涉及界面变化请附脱敏截图或说明。
- 不引入未经讨论的大型依赖或架构变更；不提交占位实现、被注释掉的功能或未完成 TODO。
- 安全问题请勿公开提交 Issue/PR，按 [SECURITY.md](SECURITY.md) 私下报告。

## 许可

提交贡献即表示你同意以 [MIT License](LICENSE) 授权你的贡献，并确认内容为你本人原创或具有相应授权。
