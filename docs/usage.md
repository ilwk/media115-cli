# 使用指南

[返回首页](../README.md)

## 安装与配置

Go 1.25，标准库实现，无额外运行时。构建或下载对应平台的 `strm`（Windows 为 `strm.exe`）放入 PATH。将 [`skills/strm-go`](../skills/strm-go/) 安装到使用的 Agent 的 Skills 目录。所有配置通过平台自带的环境变量方式加载；[`.env.example`](../.env.example) 是配置示例，CLI 不会自行加载 `.env`。

| 环境变量 | 用途 |
|---|---|
| `STRM_GO_115_TOKEN` | 有权访问的 115 Open API access token（可能过期，当前需使用者更新） |
| `STRM_GO_115_COOKIE` | 同一 115 账号的登录 Cookie，仅分享目录、转存接口使用 |
| `TMDB_TOKEN` | TMDB API 读访问令牌 |
| `PANSOU_URL`、`PANSOU_TOKEN` | 已配置的搜索服务地址与可选 bearer token |
| `STRM_GO_115_ROOT_MOVIES` / `STRM_GO_115_ROOT_TV` / `STRM_GO_115_ROOT_ANIME` | 已存在的目标分类目录 ID（非 0），从 TMDB 类型自动选择 |
| `STRM_GO_PLAY_SECRET` | 至少 32 字符的随机稳定密钥；生成 STRM 和 serve 必须一致 |
| `MEDIA_SERVER_TOKEN` | Emby/Jellyfin API key |

Cookie 和 access token 均需使用者自行合法配置，严禁提交进 Git。两个 115 凭据必须对应同一账号，且都能访问目标目录。Agent 需在安装 CLI 的机器上运行命令。`serve` 默认监听本机 `127.0.0.1:8091`，若 Emby/Jellyfin 在别的容器或机器，按实际可信网络配置监听和反向代理；不应向公网裸露。HMAC 播放链接相当于访问凭证，只向授权播放器提供，密钥轮换后需要重新生成 STRM。

配置完成后运行 `strm --help` 检查安装。

## 使用流程

先启动播放服务，示例端口根据你的内网调整：

```sh
strm serve --listen 127.0.0.1:8091
```

常驻时可参照[部署指南](deployment.md)由 systemd 或 NixOS 管理。另一个终端由 Agent 或用户调用 CLI。搜索可选，只用于有权访问的资料；不安装新的盘搜服务。

```sh
strm identify --query 'Example' --source tmdb
strm search --query 'Example' --source pansou --provider 115
```

**导入已有网盘目录**（示例 ID 都是假数据；Linux shell，Windows PowerShell 7 可用相同命令，或 `Out-File -Encoding utf8NoBOM` 确保 JSON 文件采用无 BOM UTF-8）：

```sh
strm plan --folder 123 --type tv --source tmdb --id 456 > owned-plan.json
# 核对预览后，已授权移动时才执行；否则略过 apply
strm apply --plan owned-plan.json --confirm
strm sync --plan owned-plan.json --output /path/to/media --base http://127.0.0.1:8091
strm refresh --url http://127.0.0.1:8096
```

**转存有权访问的分享**：私下准备 JSON 文件 `share.json`，含 `url`、可选 `password`；不写入 Git 或日志。选择一个作品文件夹，先确认预览，再执行。

```sh
strm share-list --share-file share.json --folder 0
strm share-plan --share-file share.json --folder 123 --type tv --source tmdb --id 456 > share-plan.json
strm receive --share-file share.json --plan share-plan.json --confirm > owned-plan.json
strm sync --plan owned-plan.json --output /path/to/media --base http://127.0.0.1:8091
strm refresh --url http://127.0.0.1:8096
```

预览包含作品、类别、文件与季集，`receive` 直接分类转存，保留云端原始文件名（本地 STRM 标准化）。同名同 SHA1 且大小一致的文件复用；同名不同内容拒绝，不自动覆盖或删除。转存后重新列目标目录并使用本账户的实际文件 ID/提取码生成可播放计划。批量写接口失败时不自动重复提交。`share-plan` 不可直接生成 STRM；必须先接收、验证。首次使用建议在一个小型测试目录验证。对 STRM 的文件名/路径变更与删除暂不自动追踪。
