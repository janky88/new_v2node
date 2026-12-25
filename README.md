# new_v2node

基于 [wyx2685/v2node](https://github.com/wyx2685/v2node) 的二次开发，增加 Tsubasa UDP 流式节点支持，同时保留原有协议。

**当前状态：开发测试版，非生产发布。** V2Board 专用 API、500 账户分片、用户独立凭据、流量幂等账本、独立订阅已在本地隔离夹具联调；原版 Laravel 8 的安全依赖审核仍阻断正式环境验收。真实 V2Board / MySQL / Webman / 管理 UI / Yamabiko 手机端及正式服务器尚未完整验证。不要覆盖生产节点或运行上游的一键安装脚本来安装本分支。

## 支持范围

- 上游 Tsubasa streams-only TCP、UDP datagram；独立用户密码、每节点 50 个注册凭据（上游 64 个上限不变）。
- 500 个用户分配 10 个独立 NodeID / UDP 端口。本地 节点运行实例仍需各自配置。面板负责稳定分片，禁止共享凭据。
- 现有 config、用户快照、200/304 区分（空名单为 HTTP 200 + []）、独立 HTTPS 认证、批次 ID / 流量 ACK / 持久重试、活跃连接计数。
- 域名/IP/端口阻断及公共目标防护；未知路由动作、GeoIP/GeoSite、传统 TLS、FakeTCP 或其它未实现模式拒绝，不静默放行。设备限制只保证当前 shard，并非跨节点全局。

## 联调与验证

- 节点：真实上游客户端、本地 TCP/UDP echo、用户撤销、限额与原 VLESS 回归；Go 全量测试。10 个 UDP 实例、500 独立凭据、150 同时真实 TCP 流全通过（隔离实测 62.72 秒，不代表生产吞吐量）。
- 面板隔离夹具：Laravel 12 + SQLite，使用本次真实路由与 Controller；节点 HTTPS 拉取、Yamabiko 协议订阅解析、双 UID 流量入账及同批次重试。
- V2Board 原版 Laravel 8 / Symfony YAML 4 安全审计拒绝，保持审计开启；MariaDB 隔离运行受当前测试环境 Unix socket 限制。以上夹具不等于原版全栈验收。

详情见 [开发接入说明](docs/TSUBASA.zh-CN.md)。V2Board 修改源码单独交付，不包含在 node 仓库中。

## 构建（开发者）

Go 1.27.3+（本地测试使用 1.27.5）：

```bash
GOEXPERIMENT=jsonv2 go test -count=1 ./...
bash script/build-tsubasa-release.sh
```

Linux amd64 / arm64 专用 tar.gz 含程序、两套 LICENSE 及 Tsubasa NOTICE，另有 SHA-256。仓库独立手动 GitHub Actions 工作流只生成验证 artifacts，不创建 GitHub Release。

**目前没有已验收的固定 Release/tag，暂不提供生产一键安装命令。** `script/install-tsubasa.sh` 默认仅预检，必须由管理员指定审核过的 repo、tag、SHA-256、安装目录及明确 `--apply`，不会修改配置、systemd、服务或防火墙。

## 许可

原 v2node 内容按 MPL-2.0 授权。此项目包含 Tsubasa 源码（PolyForm Noncommercial 1.0.0，仅非商业用途，不是 OSI 开源许可证），保留原始第三方 [LICENSE](third_party/tsubasa/LICENSE) 与 [NOTICE](third_party/tsubasa/NOTICE)。任何商业使用必须另外取得 Tsubasa 作者授权。
