# v2node Tsubasa 节点端实验版（非商业）
基线 v2node 17525a0；third_party/tsubasa 为 d6cf4c0 的完整源码（保留 PolyForm-Noncommercial-1.0.0 LICENSE/NOTICE）。V2Board c53d767d 原版未修改；本项目目前不是可直接适配原版面板的生产包。
## 最小协议及边界
- 独立 UDP streams-only 服务，Tsubasa TCP 流、UDP datagram，不开 TUN、不设共享 PSK、拒绝内层 IP 包；默认普通 UDP，不提供 FakeTCP、混淆伪装或其它传输扩展。
- 一个现有 Nodes[]/NodeID 对应一个独立 UDP 端口、最多 50 个 UID。500 位注册用户需要后端固定分配 10 个 NodeID/shard，每个用户只分配一个独立凭据；不把所有 500 放到同一个 listener。面板需负责分配及生成匹配客户端订阅。
- 凭据单独的 tsubasa_password，不能回退 UUID；每个节点需独立密码，至少 32 字节随机值。无有效用户名单关闭 listener。用户表变化时重新启动此 shard，现有该 shard 用户连接会中断；非实时无感热更新。
- v1 目前仅公网 TCP/UDP 直连，若面板返回自定义 routes/TLS 则拒绝启动，严禁默默绕过规则。拒绝本机、内网、链路本地、保留地址，解析后校验所有 IP，使用已解析字面地址连接。设备限制按本 shard 活动流源 IP（不是全局；需要面板分配/在线契约）。核对实际手机号客户端与真实网络前，不可宣称兼容所有客户端。
## 控制面契约（待 V2Board 实现）
现有 GET /api/v2/server/config 增加 protocol=tsubasa 及 tsubasa={version:1,mtu:1452,window:"auto",policy:"auto"}，listen_ip/server_port/base_config 按现有契约返回。传统 TLS/路由配置必须为空。GET /api/v1/server/UniProxy/user 的 JSON/MessagePack 每用户新增 tsubasa_password，ID 独立，200 users=[] 明确撤销全部；304 表示未变化。
新 POST /api/v2/server/tsubasa/push：HTTPS + Authorization: Bearer <node-token>；JSON {batch_id:"32 hex",node_id:整数,traffic:{"uid":[up,down]}}。面板必须验证 nodeToken 只对应 node_id 并对 batch_id 的重复提交原子去重，随后仅在记账成功后回复 HTTP 200 {"data":true,"batch_id":"原值"}。不允许转发到原 UniProxy push（没有批次幂等）。按实际已读/写业务字节计量，不计加密/FEC；服务器 IP/地域等内容不参与账务。
NodeConfig 新增绝对路径 TrafficStateDir（专用 0700 工作目录），每个 NodeID 持久化独立 outbox，网络错误仍保留并在下次定时重试。进程强杀会有尚未快照的内存计数丢失，正式上线前需要确定结算周期及更强持久化策略；磁盘损坏不可被确认成上报成功。
## 测试
Go 1.27.3+，使用 go mod download、go test ./...、GOEXPERIMENT=jsonv2 go build。core/tsubasa 的测试只使用回环模拟目标、真实 upstream client/server；本地测试注入函数不暴露配置开关。
## 发布和安装
保留根 MPL2 LICENSE 和第三方 LICENSE/NOTICE。先在真实 V2Board 独立测试站补齐接口和权限、统计入库、订阅；本仓库不创建 GitHub、不直接上线。未来发版使用 script/build-tsubasa-release.sh 和 script/install-tsubasa.sh。默认仅预检，安装需明确 --apply，需固定 repo、tag、独立传递的 SHA-256，脚本不修改配置或服务、不自动打开防火墙。
