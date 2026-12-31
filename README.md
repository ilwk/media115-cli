# media115-cli (working name)

轻量自托管媒体管理 CLI + Agent Skill。不内置 Web 后台、AI 模型、数据库、搜索引擎或转码服务。用户用自然语言表达意图，Skill 编排 CLI；视频留在有权访问的网盘中，本地只生成 STRM、NFO、海报。

## 架构

- `internal/search.Provider`：现有 PanSou API 客户端。
- `internal/metadata.Provider`：TMDB，将供应商数据规范化为 Work。
- `internal/drive.Provider`：115 Open API 的文件操作、直链解析；分享功能是可选的 `ShareProvider` 能力。
- `internal/library`：分类、季集命名、只读计划、批量移动/转存、STRM/NFO、签名播放。
- `cmd/media115`：组装上述 Provider、独立 JSON 命令；`serve` 是唯一常驻进程。

整体参考 [OpenStrm](https://github.com/indown/OpenStrm) 和 [巡影](https://github.com/fancydirty/mediary-scout) 的使用流程；115 分享接口参考 OpenStrm [v2.35.1 client.ts](https://github.com/indown/OpenStrm/blob/v2.35.1/apps/backend/src/services/cloud-115/client.ts)，Open API 接口参考 [115 SDK](https://github.com/OpenListTeam/115-sdk-go)。没有复制其实现。

## 配置

Go 1.25，标准库实现，无额外运行时。构建或下载对应平台的 `media115`（Windows 为 `media115.exe`）放入 PATH。将 `skills/media115` 安装到使用的 Agent 的 Skills 目录。所有配置通过平台自带的环境变量方式加载；`.env.example` 是配置示例，CLI 不会自行加载 `.env`。

| 环境变量 | 用途 |
|---|---|
| `MEDIA115_TOKEN` | 有权访问的 115 Open API access token（可能过期，当前需使用者更新） |
| `MEDIA115_COOKIE` | 同一 115 账号的登录 Cookie，仅分享目录、转存接口使用 |
| `TMDB_TOKEN` | TMDB API 读访问令牌 |
| `PANSOU_URL`、`PANSOU_TOKEN` | 已配置的搜索服务地址与可选 bearer token |
| `MEDIA115_ROOT_MOVIES` / `MEDIA115_ROOT_TV` / `MEDIA115_ROOT_ANIME` | 已存在的目标分类目录 ID（非 0），从 TMDB 类型自动选择 |
| `MEDIA115_PLAY_SECRET` | 至少 32 字符的随机稳定密钥；生成 STRM 和 serve 必须一致 |
| `MEDIA_SERVER_TOKEN` | Emby/Jellyfin API key |

Cookie 和 access token 均需使用者自行合法配置，严禁提交进 Git。两个 115 凭据必须对应同一账号，且都能访问目标目录。Agent 需在安装 CLI 的机器上运行命令。`serve` 默认监听本机 `127.0.0.1:8091`，若 Emby/Jellyfin 在别的容器或机器，按实际可信网络配置监听和反向代理；不应向公网裸露。HMAC 播放链接相当于访问凭证，只向授权播放器提供，密钥轮换后需要重新生成 STRM。

## 最小流程

先启动播放服务，示例端口根据你的内网调整：

```sh
media115 serve --listen 127.0.0.1:8091
```

另一个终端由 Agent 或用户调用 CLI。搜索可选，只用于有权访问的资料；不安装新的盘搜服务。

```sh
media115 identify --query 'Example' --source tmdb
media115 search --query 'Example' --source pansou --provider 115
```

**导入已有网盘目录**（示例 ID 都是假数据；Linux shell，Windows PowerShell 7 可用相同命令，或 `Out-File -Encoding utf8NoBOM` 确保 JSON 文件采用无 BOM UTF-8）：

```sh
media115 plan --folder 123 --type tv --source tmdb --id 456 > owned-plan.json
# 核对预览后，已授权移动时才执行；否则略过 apply
media115 apply --plan owned-plan.json --confirm
media115 sync --plan owned-plan.json --output /path/to/media --base http://127.0.0.1:8091
media115 refresh --url http://127.0.0.1:8096
```

**转存有权访问的分享**：私下准备 JSON 文件 `share.json`，含 `url`、可选 `password`；不写入 Git 或日志。选择一个作品文件夹，先确认预览，再执行。

```sh
media115 share-list --share-file share.json --folder 0
media115 share-plan --share-file share.json --folder 123 --type tv --source tmdb --id 456 > share-plan.json
media115 receive --share-file share.json --plan share-plan.json --confirm > owned-plan.json
media115 sync --plan owned-plan.json --output /path/to/media --base http://127.0.0.1:8091
media115 refresh --url http://127.0.0.1:8096
```

预览包含作品、类别、文件与季集，`receive` 直接分类转存，保留云端原始文件名（本地 STRM 标准化）。同名同 SHA1 且大小一致的文件复用；同名不同内容拒绝，不自动覆盖或删除。转存后重新列目标目录并使用本账户的实际文件 ID/提取码生成可播放计划。批量写接口失败时不自动重复提交。`share-plan` 不可直接生成 STRM；必须先接收、验证。首次使用建议在一个小型测试目录验证。对 STRM 的文件名/路径变更与删除暂不自动追踪。

## 本地开发和发布

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o bin/media115 ./cmd/media115
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o bin/media115.exe ./cmd/media115
```

GitHub Actions 工作流提供 Linux amd64/arm64、Windows amd64、macOS arm64 构建和包含同一份 Skill 的下载包；在 GitHub 上运行后才产生 Actions artifact，不自动发布 Release。

## 当前边界

模拟接口测试覆盖三种 Provider、分类、移动/分享转存、冲突、幂等、STRM/NFO 和防篡改 302。真实 115、PanSou、TMDB、Emby/Jellyfin 尚未联调，真实分享接口可能有账号/版本差异，需验证后再作为生产方案。尚不支持账号自动刷新、字幕同步、非明确 SxxExx 集数、全库增量事件、订阅追更或音乐管理。只管理有权访问的内容，不提供视频本身。
