# 使用指南

[返回首页](../README.md)

## 安装与配置

Go 1.25，标准库实现，无额外运行时。构建或下载对应平台的 `strm`（Windows 为 `strm.exe`）放入 PATH。将 [`skills/strm-go`](../skills/strm-go/) 安装到使用的 Agent 的 Skills 目录。所有配置通过平台自带的环境变量方式加载；[`.env.example`](../.env.example) 是配置示例，CLI 不会自行加载 `.env`。

115 已有网盘媒体直接同步和同机播放只需要以下基础配置：

```dotenv
STRM_GO_115_COOKIE=
TMDB_TOKEN=
STRM_GO_PLAY_SECRET=
STRM_GO_LIBRARY_DIR=/media
```

| 环境变量 | 用途 |
|---|---|
| `STRM_GO_115_COOKIE` | 115 App 端 Cookie，用于自有文件、分享转存及播放 |
| `TMDB_TOKEN` | TMDB API 读访问令牌 |
| `STRM_GO_PLAY_SECRET` | 至少 32 字符的随机稳定密钥；生成 STRM 和 serve 必须一致 |
| `STRM_GO_LIBRARY_DIR` | 本地 STRM、NFO、海报输出根目录 |
| `STRM_GO_115_ROOT` | 云端整理、转存的唯一总目录 ID（非 0）；自动创建 Movies / TV / Anime、作品及季目录 |
| `STRM_GO_GUANGYA_CLIENT_ID`、`STRM_GO_GUANGYA_TOKEN` | 光鸭已授权的应用 ID 和访问令牌；仅使用光鸭时填写 |
| `STRM_GO_GUANGYA_ROOT` | 光鸭整理总目录 ID（非 0） |
| `STRM_GO_DEFAULT_DRIVE` | 可选默认网盘（`115` 或 `guangya`）；仅配置一家时自动选用，两家都配置时默认 115 |
| `PANSOU_URL`、`PANSOU_TOKEN` | 搜索服务地址与可选 bearer token，只在搜索时需要 |
| `STRM_GO_PLAY_URL` | 播放服务地址，默认 `http://127.0.0.1:8091`；跨主机或容器请配置可达地址 |
| `STRM_GO_WEB_PASSWORD` | 启用可选 Web UI 时必填，独立强密码（至少 16 字符） |
| `MEDIA_SERVER_URL`、`MEDIA_SERVER_TOKEN` | 可选的 Emby/Jellyfin API 地址与密钥；配置后 sync 自动刷新 |

凭据由使用者自行合法配置，严禁提交进 Git。115 不需要 Open API Token，需有效 App 端 Cookie；网页版 Cookie 可能仅支持目录读取，不能播放。光鸭使用[官方 Open API](https://github.com/guangyapan/agent-skills/tree/master/skills/guangyapan-open-api)，应用需要相应权限，Token 过期后手动更新。Agent 需在安装 CLI 的机器上运行命令。`serve` 默认监听本机 `127.0.0.1:8091`，若 Emby/Jellyfin 在别的容器或机器，按实际可信网络配置监听和反向代理；不应向公网裸露。HMAC 播放链接相当于访问凭证，只向授权播放器提供，密钥轮换后需要重新生成 STRM。

配置完成后运行 `strm --help` 检查安装。

## 使用流程

启动播放服务：

```sh
strm serve
```

常驻时可参照[部署指南](deployment.md)由 systemd 或 NixOS 管理。CLI 可在另一终端或由 Agent 按需调用。

### 搜索与识别

```sh
strm search 'Example'
strm identify 'Example'
```

搜索可选，使用已配置的盘搜服务查找有权访问的候选资源。`--provider` 可筛选网盘类型，默认使用当前默认网盘。识别通过 TMDB 确定作品类型和 ID，供后续入库；如有多个候选，请先确认正确作品。

### 导入已有网盘目录

```sh
strm identify 'Example'
strm list 123
strm import --work tv:456 123 > plan.json
strm sync plan.json
```

这里 123 是选定的源文件夹 ID，456 是 TMDB ID，电影使用 `--work movie:456`。以上流程不移动网盘文件。需要整理时先审阅预览，获得当次移动授权后，改为执行：

```sh
strm import --confirm plan.json > owned-plan.json
strm sync owned-plan.json
```

### 使用光鸭

```sh
strm list --drive guangya 0
strm import --drive guangya --work tv:456 FOLDER_ID > plan.json
strm sync plan.json
```

确认需要移动时执行 `strm import --confirm plan.json > owned-plan.json`。计划记录网盘类型，后续确认、同步和 302 自动使用该网盘的根目录和凭据，无需重复传 `--drive`。光鸭目前支持自有文件整理和直链播放，不支持分享转存。

### 转存有权访问的 115 分享

私下准备 JSON 文件 `share.json`，包含 `url` 和可选 `password`，不要将分享文件或计划写入 Git 或日志。先检查分享目录，选择一个明确的作品文件夹：

```sh
strm list --drive 115 --share-file share.json 0
strm import --drive 115 --work tv:456 --share-file share.json 123 > share-plan.json
# 审阅计划，确认已获授权后执行：
strm import --confirm --share-file share.json share-plan.json > owned-plan.json
strm sync owned-plan.json
```

只有已确认包含单部作品的分享才能选择根目录 ID 0。预览包含作品、类别、文件与季集，不移动、不转存；确认后直接转存到总目录下的目标分类并保留网盘原始文件名。相同名称、SHA1 与大小的文件会复用；同名不同内容时停止，不覆盖或删除。转存后验证本账户拥有的文件 ID 与提取码，再生成可播放计划。批量写接口失败时不自动重复提交。每个进程按网盘适配器限速；115 风控或限流时停止任务，稍后核实后再试。

`sync` 创建 STRM、NFO 和海报，复用相同文件，不覆盖不同内容。如果设置了 `MEDIA_SERVER_URL` 与 `MEDIA_SERVER_TOKEN`，成功同步后自动请求媒体库刷新。仅配置 URL 未配置 Token 会在写文件前失败。需要跳过刷新时使用 `strm sync --no-refresh owned-plan.json`。

示例 ID 均为假数据；输出计划使用不同文件名，避免覆盖尚未读取的计划。Linux shell 或 Windows PowerShell 7 可使用这些命令（若手动保存 JSON，确保 UTF-8 无 BOM）。实际使用前先验证小型测试目录。

### 命令帮助

```sh
strm --help
strm import --help
strm list --help
strm sync --help
```

可以独立执行 `strm refresh` 请求媒体库刷新。选项放在位置参数之前；`sync` 的 `--output`、`--base` 可覆盖默认配置。CLI 标准输出为 JSON，错误写入标准错误，方便 Agent 和脚本组合。


## 极简 Web UI

使用已有 115、TMDB、PanSou 和 STRM 配置，另设一个至少 16 字符的独立随机密码 `STRM_GO_WEB_PASSWORD`。转存需要已配置 `STRM_GO_115_ROOT` 和可写的本地媒体库目录。

```sh
strm serve --web
```

打开 `http://127.0.0.1:8091`，浏览器认证用户名 `strm`，密码为你配置的值。搜索片名，点击结果的「转存」，选择正确的作品与分享目录，预览并确认后自动转存、生成 STRM/NFO/海报，按配置刷新媒体库。若转存完成但本地同步失败，可以仅重试同步；不会再次转存。预览和重试状态只在内存中短暂保存（15 分钟），没有数据库或任务队列。

Web UI 目前只支持 115 分享转存；光鸭自有文件仍使用 CLI。默认 `strm serve` 不启用 UI。Web UI 与 302 共用一个进程，本机访问最简单，跨主机使用可信的 HTTPS 反代，不公开 Cookie、密码或签名链接。保持配置文件私有。
