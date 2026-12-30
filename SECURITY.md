# 安全策略

本项目是用于**授权蓝牙安全测试与设备验证**的工具，具备有界 SDP/L2CAP/GATT 协议负载与 GATT 写入能力。请仅在拥有或已获得明确书面授权的设备与射频环境中使用。

- 默认部署面向隔离实验室内网，**默认无登录鉴权**；跨网使用请置于带认证与 TLS 的反向代理之后，或设置 `BT_API_TOKEN` 启用 API 令牌鉴权（`/api/v1/health` 豁免）。
- 所有测试为有界正常协议负载，不含畸形帧 Fuzzing、任意链路层注入或 RF 干扰；`completed` 不等于目标 DoS 或业务影响。
- 证据 `verify` 只证明文件与 manifest 的 SHA-256 一致（完整性），不证明空口到达或目标状态。
- 不要在仓库、Issue 或日志中提交真实凭证、API 令牌、私有 IP、设备 MAC 或敏感证据文件。

完整的安全策略、测试硬上限、API 防护、数据/凭证处理与能力边界见 [docs/SECURITY.md](docs/SECURITY.md)。相关文档：[docs/EVIDENCE.md](docs/EVIDENCE.md)、[docs/HARDWARE.md](docs/HARDWARE.md)、[docs/DEPLOY.md](docs/DEPLOY.md)。

## 报告安全问题

请勿公开提交安全漏洞 Issue。请通过 GitHub Security Advisories 私有报告：[提交安全漏洞报告](https://github.com/addxemmm/Bluetooth_Test_Tool/security/advisories/new)。请附受影响版本、复现步骤、影响评估与修复建议，并在协调披露前保持保密。
