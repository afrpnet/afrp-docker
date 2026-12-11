# AFRP OIDC Client - Docker

<div align="center">
  <img src="https://raw.githubusercontent.com/afrpnet/afrp-docker/master/logo-banner.png" alt="AFRP Logo" width="320"/>
</div>

Docker 版 AFRP 内网穿透客户端，通过浏览器管理 frpc。无需安装桌面应用，一键部署即可使用。

## 特性

- 🌐 **纯 Web 界面**：浏览器访问，跨平台兼容，无需安装客户端
- 🔐 **OIDC 认证**：复用官网账号登录，密钥按账号独立保存
- 👥 **多账号切换**：登录页可保存多个账号，一键切换，各自记住服务器与密钥
- 🖥 **服务器记忆**：每个账号记住上次选择的服务器，登录后自动回填，无需重新选择
- 🔒 **连接中锁定**：frpc 运行期间服务器下拉框锁定，避免误切节点导致断连
- 🛠 **隧道管理**：Web 界面增删改隧道（TCP/UDP/HTTP/HTTPS/STCP/SUDP/XTCP）
- 📊 **实时日志**：Web 界面查看 frpc 运行日志
- 💾 **配置持久化**：Docker volume 保存配置、密钥、隧道
- ⬆️ **二进制程序在线升级**：页面直接检测并升级 frpc 二进制程序，校验 SHA-256 后落盘到数据卷
- ✅ **官方二进制程序**：直接使用 fatedier/frp 官方镜像中的 frpc，保证版本正确性
- 🔢 **版本标识**：登录前后页面标题旁以淡灰小字显示镜像版本号

## 快速开始

```bash
# 拉取镜像（建议指定版本号，latest 随时会变）
docker pull afrp/afrp:1.4.4

# 运行容器（配置持久化到 docker volume）
docker run -d \
  --name afrp-web \
  --restart unless-stopped \
  -p 127.0.0.1:8000:8000 \
  -p 127.0.0.1:7400:7400 \
  -v afrp-data:/data \
  -e AFRP_WEB_USER=你的面板账号 \
  -e AFRP_WEB_PASSWORD=你的面板密码 \
  afrp/afrp:1.4.4

# 访问 Web UI（默认面板只监听回环，用 SSH 隧道打开）
ssh -L 8000:127.0.0.1:8000 root@<服务器IP>
# 然后浏览器打开 http://127.0.0.1:8000，用上面设置的面板账号密码登录
```

> ⚠️ `-v afrp-data:/data` 必须挂载。配置、Client Secret、隧道都存放在 `/data` 下，漏挂卷会新建匿名卷，表现为「重启后又要重新登录、密钥又变成未设置」。

> 🔒 **面板可以公网访问，但前提是设了强口令**。面板能读写客户端密钥、能用容器里的 frpc 身份开公网隧道，所以默认示例仍只绑 `127.0.0.1`（走 SSH 隧道最稳）；确实要公网暴露，把端口映射改成 `-p 8000:8000`，同时必须：
>
> - 设置 `AFRP_WEB_USER` / `AFRP_WEB_PASSWORD` 为强口令（自动生成的口令别用在公网），别用空口令；
> - 前面挂一层 HTTPS 反代（Caddy / Nginx），面板本身只提供 HTTP，别裸奔在公网上；
> - 防火墙只放行反代的那一个端口，frpc 管理面板 7400 继续只绑回环、不映射到公网；
> - 密钥在数据卷里是加密存放的（见下方 🔐 说明），页面也不再回显明文；但面板一旦被登入，仍能改配置、重新签发密钥——口令强度是唯一防线。

> 💡 `-p 127.0.0.1:7400:7400` 是 frpc 自带管理面板的端口，同样只在本机监听；不用管理面板可以不映射。

> 🔐 面板所有接口都要口令，建议用环境变量指定，别依赖自动生成（生成的口令只落在 `/data/config/web_auth.json` 和容器日志里）。

### 访问鉴权

面板所有接口（含首页）都要鉴权，三种方式任选其一：

| 方式 | 用法 |
|------|------|
| 浏览器 | 打开面板时弹出的登录框，输入账号口令 |
| HTTP Basic | `curl -u <账号>:<口令> http://127.0.0.1:8000/api/status` |
| 令牌头 | `curl -H "X-AFRP-Token: <口令>" http://127.0.0.1:8000/api/status` |

账号口令的来源与设置：

```bash
# 1. 看自动生成的口令
docker logs afrp-web 2>&1 | grep "面板访问口令"

# 2. 已落盘的口令（容器重建后依然有效）
docker exec afrp-web cat /data/config/web_auth.json

# 3. 启动时自己指定（推荐，密码不落在日志里）
docker run -d --name afrp-web --restart unless-stopped \
  -e AFRP_WEB_USER=admin \
  -e AFRP_WEB_PASSWORD='换成你自己的强口令' \
  -p 127.0.0.1:8000:8000 \
  -v afrp-data:/data \
  afrp/afrp
```

| 环境变量 | 默认值 | 说明 |
|------|------|------|
| `AFRP_WEB_USER` | `admin` | 面板登录账号 |
| `AFRP_WEB_PASSWORD` | 自动生成 | 面板登录口令；不设则随机生成并写入 `/data/config/web_auth.json` |
| `AFRP_WEB_ADDR` | `:8000` | 面板监听地址，容器内一般不用改 |

同一来源连续输错 10 次会被临时锁定 15 分钟；口令存放在 `/data/config/web_auth.json`（权限 600），`config.json` 与 `frpc.toml` 也改为 600 权限存放（老版本留下的宽松权限会在下一次写回时自动收紧）。

> 🇨🇳 **国内推荐用自有域名源** `pull.afrp.net/afrp/afrp`（EdgeOne 加速，地址短，镜像层由客户端直连国内 OSS）。

## 镜像源

同一镜像发布到四个源，内容完全一致，任选其一：

| 源 | 拉取命令 | 适用 |
|------|------|------|
| 自有域名（推荐国内） | `docker pull pull.afrp.net/afrp/afrp:latest` | 国内，走 EdgeOne 加速 |
| 阿里云 ACR 个人版 | `docker pull crpi-31z6v1rz7y15fca2.cn-beijing.personal.cr.aliyuncs.com/afrp/afrp:latest` | 国内 |
| Docker Hub | `docker pull afrp/afrp:latest` | 海外 |
| GitHub Container Registry | `docker pull ghcr.io/afrpnet/afrp-docker:latest` | 海外 |

用哪个源拉取，`docker run` 时就写同一个地址：

```bash
docker run -d --name afrp-web --restart unless-stopped \
  -p 127.0.0.1:8000:8000 -p 127.0.0.1:7400:7400 \
  -v afrp-data:/data \
  -e AFRP_WEB_USER=你的面板账号 \
  -e AFRP_WEB_PASSWORD=你的面板密码 \
  pull.afrp.net/afrp/afrp:1.4.4
```


## 使用说明

1. **登录**：输入官网账号和密码，勾选「记住我」可保存账号以便下次一键登录
2. **服务器**：选择节点。系统会按账号记住这次选择，下次登录自动回填；frpc 运行期间下拉框锁定，需先停止才能切换
3. **Client Secret**：首次使用需粘贴官网「连接说明」里的密钥，或在页面点击「生成新密钥」由官网接口签发。密钥按账号保存，切换账号时自动取用对应密钥并写入 `frpc.toml`。页面上的密钥**只显示掩码和磁盘上的密文**，不回显明文；点「生成新密钥」后明文只在弹窗里出现一次，请当场复制保存
4. **隧道**：点击「+ 添加隧道」填写名称、类型、本地 IP/端口等信息，保存后自动重启 frpc 使其立即生效；「隧道管理」标题右侧的「配置文件」可打开 `frpc.toml` 直接编辑，保存后文件里的隧道会同步到隧道列表，并自动重启 frpc；在 frpc 管理面板的「配置」页改过 `frpc.toml` 后，回到网页点「刷新」即可看到这些隧道
5. **启动**：点击「启动」按钮，frpc 开始运行；「停止」可断开。点过「启动」后，容器或系统重启会自动把 frpc 拉起来（进程意外退出也会自动重拉）；点「停止」则不再自动启动
6. **管理面板**：「状态」下方的小字勾选项「启用 frpc 管理面板」可开启 frpc 自带的 Web 面板，勾选后自动生成随机账号密码、写入 `frpc.toml` 的 `webServer` 段和 `[store]` 段并重启 frpc，下方会显示面板地址、账号和密码（Docker 部署需映射该端口，且只绑本机：`-p 127.0.0.1:7400:7400`）
7. **监控**：查看运行状态与实时日志；「frpc 二进制程序」卡片可查看当前二进制程序版本并在线升级
8. **主题**：登录卡片右上角（登录后位于「退出登录」旁）可切换深色 / 浅色，默认跟随系统，选择结果记在浏览器本地

## 升级

镜像发布后按以下顺序更新（**务必保留数据卷**）：

```bash
docker stop afrp-web && docker rm afrp-web
docker pull afrp/afrp:1.4.4
docker run -d --name afrp-web --restart unless-stopped \
  -p 127.0.0.1:8000:8000 -p 127.0.0.1:7400:7400 \
  -v afrp-data:/data \
  -e AFRP_WEB_USER=你的面板账号 \
  -e AFRP_WEB_PASSWORD=你的面板密码 \
  afrp/afrp:1.4.4
```

> 拉取地址请换成当初部署时用的那个源（见上方「镜像源」），四个源的镜像内容一致，换源不影响数据卷。端口绑定和口令环境变量要和首次部署时保持一致，别在升级时漏掉。

仓库内的 `deploy.sh` 已包含上述命令，可直接执行：

```bash
ssh root@<服务器地址> 'bash -s' < deploy.sh
```

## 配置说明

### 数据持久化

配置和日志保存在 Docker volume `afrp-data` 中：

```bash
# 查看配置目录
docker exec afrp-web ls /data

# 备份配置
docker run --rm -v afrp-data:/data -v $(pwd):/backup alpine tar czf /backup/afrp-backup.tar.gz /data

# 恢复配置
docker run --rm -v afrp-data:/data -v $(pwd):/backup alpine tar xzf /backup/afrp-backup.tar.gz -C /
```

| 路径 | 说明 |
|------|------|
| `/data/config/config.json` | 主配置：账号、服务器、密钥、隧道列表（密钥字段加密存放） |
| `/data/config/master.key` | 加密主密钥（首次运行自动生成，权限 600） |
| `/data/config/frpc.toml` | 自动生成的 frpc 配置，启动时直接使用 |
| `/data/config/frpc_store.json` | 管理面板的代理存储文件（启用管理面板后生成） |
| `/data/config/web_auth.json` | 面板登录账号口令（未用环境变量指定时自动生成） |
| `/data/core/frpc` | 在线升级后的 frpc 二进制程序（未升级时使用镜像内置版本） |
| `/data/logs/frpc.log` | frpc 运行日志 |

`config.json` 中几个关键字段：

| 字段 | 说明 |
|------|------|
| `user` | 当前登录的官网用户名（frpc 的 `clientID` 即此值） |
| `account_secrets` | 账号 → Client Secret 映射，切换账号时按账号取用 |
| `account_servers` | 账号 → 最后选择的服务器 ID，登录时自动恢复 |
| `client_secret` | 当前账号的密钥（旧版单账号配置，升级后会自动归档进 `account_secrets`） |

> 🔐 密钥、登录令牌这些敏感字段在 `config.json` 里是加密存放的（`enc:v1:` 开头），主密钥在 `/data/config/master.key`；老版本留下的明文配置读写一次就自动转成密文。主密钥可用环境变量 `AFRP_WEB_MASTER_KEY` 指定（32 字节 hex 或 base64），便于把密钥放到数据卷之外；主密钥丢了，配置里的密钥就解不开，只能重新登录重新签发。
>
> 面板的页面和接口都不回显密钥明文：Client Secret 卡片只显示掩码和密文，`frpc.toml` 里的密钥在页面上是占位符（保存时自动还原）。`frpc.toml` 里的密钥是 frpc 认证必须用的明文，只落在数据卷里（权限 600），不进日志、不进接口响应。

### 管理面板与隧道管理

「状态」下方勾选「启用 frpc 管理面板」后，页面自动生成随机账号密码并写入 `frpc.toml` 的 `webServer` 段与 `[store]` 段，同时重启 frpc 使配置生效；下方提示里会给出面板地址、账号和密码。

启用管理面板后，frpc 会在代理存储文件 `/data/config/frpc_store.json` 中记录面板里增删改的隧道。

- 「隧道管理」列表会合并三处记录：网页里添加的隧道、面板里创建的隧道、`frpc.toml` 里的隧道，点「刷新」即可看到最新改动
- 面板创建的隧道会并入 `config.json` 的隧道列表，之后可以直接在网页里编辑、删除；改动同时写回存储文件，frpc 侧保持一致
- 面板的「配置」页直接改写 `/data/config/frpc.toml`，改动后点「刷新」，这些隧道同样会并入列表，标有「配置文件」角标
- 在 `frpc.toml` 里改了 `webServer.user` / `webServer.password`，账号密码会同步回 `config.json`，页面提示里的账号密码随之改变，重新生成配置时也不会被旧值覆盖
- 名称相同的隧道以面板记录为准，避免 frpc 因代理重名启动失败
- 隧道增删改后会重新生成 `frpc.toml` 并重启 frpc，改动立即生效
- 重新生成 `frpc.toml` 时会保留面板设置的其它字段（如 `transport.useEncryption`），不会因为在网页里编辑就丢失
- 字段不全的隧道（缺 name/type/localIP/localPort，或 http 缺域名）在 `frpc.toml` 里整段注释掉，不会让 frpc 启动失败，补全后自动恢复
- frpc 启动时同样会校验存储文件里的代理，所以存储文件里字段不全的记录会被自动清掉，配置仍保留在隧道列表里待修复
- 未启用管理面板时，frpc 不加载代理存储文件，列表只显示网页里的隧道和 `frpc.toml` 里的隧道

### frpc 版本

frpc 二进制直接从 `fatedier/frpc` 官方镜像复制，无需手动下载，保证版本正确性和兼容性。镜像内的版本号记录在 `/usr/local/share/frpc-version`，页面「frpc 二进制程序」卡片会显示为「镜像内置」。

官方 frpc 镜像没有 `latest` 标签，`FROM` 只能写具体版本，所以版本由构建参数 `FRPC_VERSION` 传入：CI 每次构建都会先解析当前最新版本（优先取官网 `manifest.json`，取不到再退回 fatedier/frp 的最新 release），再传给 Dockerfile，因此每次发布出来的镜像内置基线都是当时最新的 frpc；本地手动构建时用 Dockerfile 里的默认值。

```bash
# 本地构建指定版本
docker build --build-arg FRPC_VERSION=v0.72.0 -t afrp/afrp .
```

页面上的「frpc 二进制程序」卡片可以直接在线升级，不用重建镜像：

- 版本检测走官网的 `manifest.json`，显示当前版本、镜像内置版本和可升级的最新版本
- 点「升级二进制程序」从 CDN 下载对应架构的 frpc，校验 SHA-256 后装到 `/data/core/frpc`，完成后自动重启 frpc
- 升级后的二进制程序放在数据卷里，重建容器不会丢；「恢复内置版本」删掉它，回到镜像自带的基线
- 升级前会先执行一次新二进制程序确认能跑起来，架构不符时不会覆盖现有二进制程序

如需固定某个版本的基线（例如验证旧版本），构建时传 `FRPC_VERSION` 即可：

```bash
docker build --build-arg FRPC_VERSION=v0.71.1 -t afrp/afrp .
```

## API 接口

以下接口全部需要鉴权（HTTP Basic、会话 Cookie 或 `X-AFRP-Token` 令牌头）。

| 端点 | 方法 | 说明 |
|------|------|------|
| `/api/login` | POST | 官网账号密码登录，返回服务器列表、账号上次选择的服务器等 |
| `/api/user` | GET | 当前登录用户信息（含 OIDC 认证状态、密钥是否已设置） |
| `/api/config` | GET | 获取当前配置（不回显 Client Secret、登录令牌等密钥） |
| `/api/config` | POST | 保存配置（服务器地址/端口/ID、Client Secret、管理面板开关）；开关变化时自动补齐默认配置、随机生成账号密码并重启 frpc |
| `/api/secret` | GET | 获取当前账号的 Client Secret 状态（只返回掩码和磁盘上的密文，不回显明文） |
| `/api/secret` | POST | 保存或轮换 Client Secret（`action: save` / `rotate`）；`rotate` 的响应里带一次明文供抄走 |
| `/api/panel-credential` | GET | 获取 frpc 管理面板的账号密码 |
| `/api/frpc-toml` | GET | 读取当前 frpc.toml 内容（密钥显示为占位符，保存时自动还原） |
| `/api/frpc-toml` | POST | 保存 frpc.toml，把文件里的 `[[proxies]]` 同步到隧道列表，并重启 frpc |
| `/api/tunnels` | GET | 隧道列表（网页配置 + 管理面板存储文件 + frpc.toml 里的隧道，后两者会并入 config.json） |
| `/api/tunnels` | POST | 新增或更新隧道（按名称覆盖），同步写回存储文件并重启 frpc |
| `/api/tunnels` | DELETE | 删除隧道（按名称），同时从存储文件和 frpc.toml 移除并重启 frpc |
| `/api/start` | POST | 启动 frpc |
| `/api/stop` | POST | 停止 frpc |
| `/api/status` | GET | 运行状态，同时返回当前账号选中的服务器 ID |
| `/api/log` | GET | 获取最新日志 |
| `/api/core` | GET | frpc 二进制程序信息：当前版本、镜像内置版本、清单里的最新版本 |
| `/api/core/upgrade` | POST | 下载并校验最新二进制程序，装到 `/data/core/frpc`，完成后重启 frpc |
| `/api/core/restore` | POST | 删除升级的二进制程序，恢复镜像内置版本 |

## 开发

```bash
# 本地运行 Go 后端（需 Go 1.22+）
go run main.go

# 访问 http://localhost:8000
# 本地没有 /data 目录权限时可指定数据目录
AFRP_WEB_PASSWORD=devpass go run main.go
```

## 构建

```bash
# 本地构建镜像
docker build -t afrp/afrp .

# 运行测试
docker run -d --name afrp-web -p 127.0.0.1:8000:8000 -p 127.0.0.1:7400:7400 -v afrp-data:/data afrp/afrp
```

## 项目结构

```
afrp-web/
├── main.go              # Go 后端（HTTP API + frpc 进程管理）
├── core.go              # frpc 二进制程序版本检测与在线升级
├── web/index.html       # Web UI（原生 HTML/JS）
├── Dockerfile           # 多阶段构建（从 fatedier/frp 官方镜像复制 frpc）
├── deploy.sh            # 服务器端容器更新脚本
└── .github/workflows/   # CI 自动构建推送（打 tag 触发）
```

## 许可证

MIT
