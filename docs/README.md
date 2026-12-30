# 文档索引

| 文档 | 内容 |
| --- | --- |
| [README.md](../README.md) | 项目定位与亮点、目录结构、11 个功能视图（含 OTA Sniffer 实时清洗与历史 `.pcap` 浏览）与 8 类 DoS/非 DoS 用例、Docker 内置工具链、L1–L3+ 硬件套装、nRF52840 固件对照、一键部署/远程部署、API 示例、环境变量、常见问题与限制边界 |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 包职责、前后端边界、Python helper 协议（含 `--parent-pid` 与 `sniffer`）、适配器分类/能力矩阵/运行时策略/串口嗅探器检测、租约模型、任务生命周期、`btmon -i <adapter>` 抓包与降级、证据流水线、`.pcap` 与 BTSnoop 解析器 |
| [API.md](API.md) | 所有 `/api/v1` 端点（含 `/adapters/policy`、`/sniffer*`、`/analysis/ota`、`/fixture*`）、请求字段与默认值/范围、错误模型、任务快照、证据与抓包分析接口、curl 示例 |
| [DEPLOY.md](DEPLOY.md) | Docker & Linux 部署手册：Compose 卷与参数原因（`/dev:/dev` 等）、镜像内置工具链清单、`.env` 与国内镜像源、`install.sh` / 手工 Compose / `deploy_to_remote.py`、升级回滚、`bt-data` 备份恢复、部署后验证清单与实战排障手册 |
| [DEVELOPMENT.md](DEVELOPMENT.md) | 本地开发环境、构建与前端内嵌、测试与 Fake Runner、辅助脚本语法检查、Docker 冒烟验证、编码约定 |
| [HARDWARE.md](HARDWARE.md) | 主动硬件检测与 `BT_EXTERNAL_ONLY`、L1–L3+ 硬件套装、Zephyr `hci_usb` 编译/DFU 刷机配方（无晶振板 LFCLK RC 修复）、串口 OTA 嗅探器自动识别、BLE Fixture 要求、USB 直通与安全 |
| [EVIDENCE.md](EVIDENCE.md) | 运行目录文件、运行状态值、各用例指标、发现等级与安全评级、抓包降级与失败语义、报告结构、verify 语义与判读边界 |
| [SECURITY.md](SECURITY.md) | 授权使用、测试能力与硬上限、API/同源/令牌防护、数据与凭证处理、漏洞报告方式 |
| [../scripts/README.md](../scripts/README.md) | 部署、体检（`doctor.sh`）、冒烟（`smoke.sh`）、质量检查（`check.sh`）、构建与远程部署脚本说明 |
| [../CODE_OF_CONDUCT.md](../CODE_OF_CONDUCT.md) | 社区行为准则（Contributor Covenant v2.1） |
| [../SECURITY.md](../SECURITY.md) | 仓库根安全策略摘要与漏洞报告入口 |
| [../CONTRIBUTING.md](../CONTRIBUTING.md) | 贡献约定、测试要求、禁止提交内容与 PR 流程 |
| [../CHANGELOG.md](../CHANGELOG.md) | 版本变更记录（当前 `[Unreleased]` 与 `0.1.0`） |
