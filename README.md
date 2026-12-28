# banxunlei

轻量级 qBittorrent 反吸血守护进程，已增强支持 **PBH-BTN 协同网络协议**、**Java 版 PeerBanHelper 核心封禁规则对齐**、**SQLite (CGO 动态链接) 持久化** 与 **内嵌 WebUI 控制台**。

## 核心特性

- **Java 版 PeerBanHelper 规则对齐**：
  - 内置与 Java 版 `profile.yml` 对齐的默认 `PeerIDBlacklist`（16 条）与 `ClientNameBlacklist`（23 条）规则，支持 PBH JSON 字符串匹配器（`STARTS_WITH` / `ENDS_WITH` / `CONTAINS` / `EQUALS` / `LENGTH` / `REGEX` 及条件 `if/hit/miss`）。
  - 原生 Go 实现 Java 版 4 个内置规则脚本（`2e0-61ff-fe`、`dot-1-ipv6-tr296`、`gopeed-random-peerid`、`name-id-verify`）。
  - 实现 `ProgressCheatBlocker`（增量上传追踪、超额下载、进度回退、进度差值 + 延迟封禁窗口、持久化恢复与过期清理）。
  - 已移除旧版 Go 规则层与遗留条目，默认黑名单严格与 Java 版 `PeerBanHelper` 保持 1:1 对齐，并保留自定义黑名单、可选 `ExternalBanListURL` 与自动网段封禁（IPv4 `/24`、IPv6 `/48`）。
- **BTN 协同网络支持（基于 BTN-Spec 2.0.1 / PeerBanHelper）**：
  - 协议协商（`config` / `reconfigure`）、PoW 验证码自动求解、心跳与公网 IP 识别（`heartbeat`）。
  - 云端规则同步：`ip_allowlist`（命中后自动解封）、`ip_permissivelist`、`ip_denylist`、`rule_peer_identity`。
  - 封禁与 Swarm 上报（`submit_bans`、`submit_swarm`，GZIP 压缩分批提交 + PoW 求解；行为与 Java 版 `PeerBanHelper` 及 `Sparkle3` 对齐，由统一 `BTN.Submit` 开关控制全量上报自动封禁与活跃 Peer Swarm 增量流量，模块名自动映射为 Java 标准类名）。
  - WebUI 集成 BTN IP 档案查询与社区评论（`ip_query`）。
- **内嵌 WebUI 与 SQLite 持久化**：
  - 零前端构建依赖，单二进制文件通过 `//go:embed` 内嵌浅色模式控制台，支持 Token 鉴权、总览与实时活跃种子/在线 Peer、封禁名单（手动封禁/一键清空/解封）、历史封禁日志、种子封禁统计、IP 本地档案与 BTN 社区评论、趋势图表与 Top IP 排行、规则总览以及表单/JSON 双模式配置热重载。
  - 使用 `mattn/go-sqlite3` 并通过 `-tags "libsqlite3"` 动态链接系统 `libsqlite3`。

## 编译（CGO 动态链接系统 libsqlite3）

需要 Go 1.27.5+、C 编译器与系统 `libsqlite3-dev`：

```bash
# Debian / Ubuntu
sudo apt-get install -y gcc pkg-config libsqlite3-dev

CGO_ENABLED=1 go test -v -tags "libsqlite3" ./...
CGO_ENABLED=1 go build -tags "libsqlite3" -trimpath -ldflags="-s -w" -o banxunlei .
```

项目已配置 GitHub Actions 工作流（`.github/workflows/build.yml`），自动构建 `linux/amd64` 与 `linux/arm64` 动态链接产物并验证 `libsqlite3` 依赖。

## 配置说明

参考 `config.json`：

- `UserName` / `PassWord` / `Root`：qBittorrent WebUI 凭据与地址。
- `DataDir`：SQLite 数据库目录（默认 `./data`）。
- `BanDurationHours`：默认 12 小时。已有配置显式指定的时长仍然有效。自动网段封禁不会延长来源封禁的期限。
- `WebUI`：默认监听 `127.0.0.1:8765`。首次启动若 `Token` 为空，会自动生成并写回 `config.json`，不会打印到日志。API 使用 `Authorization: Bearer <Token>`。配置保存采用同目录临时文件替换，容器中应挂载可写的配置目录，而不是单个配置文件。
  - **子路径部署**：前端静态资源与 API 请求均已改为相对路径，支持两种反代方式：① 反代剥离前缀（如 Nginx `location /banxunlei/ { proxy_pass http://127.0.0.1:8765/; }`）时无需任何配置；② 反代保留前缀时可在 `WebUI.BasePath` 中设为 `"/banxunlei"`（访问 `/banxunlei` 会自动 301 跳转至 `/banxunlei/`）。
- `Rules`：可开关 `UseJavaDefaults`、`EnableBuiltinRules`、`AutoRangeBan`，并自定义 `PeerIDBlacklist`、`ClientNameBlacklist` 与 `PCB` 参数。

### 封禁同步

已与当前 qBittorrent 对齐且仅有新增封禁 IP 时，优先通过 `/api/v2/transfer/banPeers` 分批增量追加；启动、重连或存在过期/手动解封时，从 SQLite 重建有效封禁列表并直接全量覆盖 `banned_IPs`；写入失败时下一轮扫描自动重试。

### BTN 和隐私

以下选项默认均为 `false`：

- `BTN.Enabled`：启用 BTN 网络及缓存规则。可前往 `https://sparkle.pbh-btn.com` 申请 `AppID` 与 `AppSecret`。
- `BTN.Submit`：对齐 Java 版 `PeerBanHelper` 单一开关设计。在启用 BTN 后同时开启封禁上报（`submit_bans`，上报除手动封禁外的全部规则命中，并映射为标准 Java 模块类名）与 Swarm 上报（`submit_swarm`，按增量偏移上报活跃 Peer 流量并自动处理重连重置）；包含公开与私有种子（私有种子仅上传不可逆摘要哈希与 `torrent_is_private` 标记，由服务端隔离展示）。
- `BTN.ForceIPv4`：强制使用 IPv4（`tcp4`）连接 BTN 服务端（包括配置协商、规则同步、心跳、上报与 IP 查询），适用于不希望默认走 IPv6 的网络环境。

WebUI 保存配置时会先检查规则和变更后的下载器登录信息。`DataDir`、`WebUI.Listen` 和 `WebUI.Enabled` 不能热切换，需直接修改配置文件并重启。

## 运行

```bash
./banxunlei -c config.json
```

## 开源协议

本项目遵循 [GNU General Public License v3.0 (GPL-3.0)](LICENSE)，与上游 [PBH-BTN/PeerBanHelper](https://github.com/PBH-BTN/PeerBanHelper) 保持一致。
