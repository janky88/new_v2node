# Tsubasa 节点适配（开发测试，非商业）

基线 v2node 17525a0，Tsubasa d6cf4c0（内嵌完整源码及原许可）；V2Board c53d767d 的独立二开由单独源码交付。原版 Composer 安全审计拦截 Laravel 8、Symfony YAML4 和 Carbon2；保持原依赖、安全设置不变。Laravel12+SQLite 独立实际接口验收不是升级方案。

## 控制面与数据面

- `NodeConfig.Tsubasa: true` 时使用 HTTPS 和 Authorization: Bearer 独立节点令牌（URL query 不带 token）；`ApiHost`、`NodeID`、`ApiKey`、绝对 0700 `TrafficStateDir` 分别配置。原协议不变。
- GET /api/v2/server/config 返回 protocol=tsubasa、tsubasa={version:1,mtu:1452,window:"auto",policy:"auto"}、listen_ip、server_port、base_config。GET /api/v1/server/UniProxy/user 返回具有独立 tsubasa_password 的 UID 快照。200 users=[] 关闭监听，304 未变化。失信或超时关闭 listener；用户快照变更时重启本 shard，活动连接会暂时中断。Argon2id 完整保持上游参数，批量派生，只重算变化凭据。
- POST /api/v2/server/tsubasa/push：HTTPS Bearer；JSON {batch_id:"32 hex",node_id:整数,traffic:{"uid":[up,down]}}。每批≤50个用户名，每方向每人≤1 TiB；积压自动分批，对原始字节守恒。只有 HTTP 200 {"data":true,"batch_id":"原值"} 才确认；原 UniProxy push 不做降级。
- POST /api/v2/server/tsubasa/alive：HTTPS Bearer；JSON {node_id:整数,online:{"uid":活动连接源IP数}}，不发送 IP 本身；空名单清空在线统计。当前 shard 本地设备限制，不是所有节点跨协议全局设备限额。
- 专用客户端 /api/v1/client/tsubasa 或明确 flag=tsubasa|yamabiko 仅输出 Tsubasa，普通订阅不包含它。实际上游 Go parser 已验证，手机端 Yamabiko 未验收。
- Tsubasa streams-only 普通公网 TCP/UDP，拒绝内层 IP、内网、保留地址。DNS 后验证全部地址并固定字面地址。支持 block（plain/domain/full/regexp）、block_ip（地址/CIDR）、block_port（端口/范围）；GeoSite/GeoIP、未知路由动作、协议嗅探、FakeTCP/混淆、传统 TLS 不支持且不绕过配置。
- 500注册账户按10独立 NodeID/UDP端口、每片50，每 UID 独立密码，原上游认证上限64不动。禁用片保留历史分配，便于已发生流量结算。当前没有单逻辑节点自动启动外部主机实例、无无感热更；容量与路由必须实际配置。
- 数据计量为实际成功业务读写字节，不计 FEC/加密开销。未 ACK 的批次保留在私有 outbox，过程崩溃前尚未快照的内存字节可能丢失，永久存储故障不能声称收费成功。

## 已完成隔离验收

真实上游 Go client TCP、UDP (两 UID 120/120、122/122 原始字节)，通过真实 PHP 路由和本地 HTTPS 发 batch，模拟确认丢失/取消后相同 ID 重试；SQLite v2_user 扣除 150% 后分别 180/180、183/183，原统计保持120/120、122/122，server242/242，仅1条收据。500分配、501溢出、密钥独立与稳定、撤销、禁用、身份变更、跨片拒绝、冲突、事务回滚等在独立实际服务组件夹具验证。Go 测试还包括真实旧 VLESS loopback。

原版 Laravel8 + MySQL/MariaDB/Webman + 旧管理 UI 仍需要独立完整验收；MariaDB 本地 Unix socket 启动受当前沙箱限制。正式生产不得用独立 Laravel12 夹具替代完整网站，也不得关闭 Composer 安全审计。

## 交付与验证
Go 1.27.3+：`GOEXPERIMENT=jsonv2 go test -count=1 ./...`。进一步的 opt-in 500凭据/150实际并发本地测试：`TSUBASA_SCALE_TEST=1 GOEXPERIMENT=jsonv2 go test -v -run '^TestTenShards150Online$' -timeout=10m ./core/tsubasa`。隔离实测10个UDP实例、500个独立真实Argon2id凭据、150客户端同时TCP echo各64/64字节，62.72秒通过。认证初始 Argon2id 开销较高，实际服务器硬件负载须实测。开发者 HTTP fixture 位于单独 V2Board 源包中。

`script/build-tsubasa-release.sh` 生成 Linux amd64/arm64 专用 tar.gz 和 SHA-256；独立手动 CI 只生成 artifacts。此测试版未发布固定 tag 或 Release，故一键安装脚本不会默认拉取远端，也不会自动修改服务。根 MPL2 LICENSE 与第三方 PolyForm Noncommercial LICENSE/NOTICE 必须保留，非商业限制不变。
