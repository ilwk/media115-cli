# 开发指南

[返回首页](../README.md)

## 架构

- `internal/search.Provider`：现有 PanSou API 客户端。
- `internal/metadata.VideoProvider`：TMDB，将供应商数据规范化为 Work。
- `internal/drive.Provider`：115 App Cookie 和光鸭 Open API 的文件操作、直链解析；分享功能是可选的 `ShareProvider` 能力。
- `internal/library`：分类、季集命名、只读计划、批量移动/转存、STRM/NFO、签名播放。
- `cmd/strm`：组装上述 Provider、独立 JSON 命令；`serve` 是唯一常驻进程，`--web` 可选 UI 复用相同入库流程。

项目灵感见 [README](../README.md#项目灵感)。115 分享接口参考 OpenStrm [v2.35.1 client.ts](https://github.com/indown/OpenStrm/blob/v2.35.1/apps/backend/src/services/cloud-115/client.ts)，115 Cookie 直链参考 OpenStrm 的 `crypto.ts`，编码逻辑为 Go 移植，许可证保存在 [third-party](../third-party/)。光鸭适配依据[官方 Open API](https://github.com/guangyapan/agent-skills/tree/master/skills/guangyapan-open-api)。

Web UI 的静态 HTML/CSS/JS 由 Go embed 打包，无 Node.js 或构建依赖；仅保存有限短时预览状态。

## 扩展边界

- 网盘认证和总目录在 `cmd/strm/config.go` 按 Provider 注册，计划持久化网盘 ID，播放仅注册已配置的网盘。
- 参考 Jellyfin 的媒体类型分层：现有 `metadata.VideoProvider` 面向影视；未来音乐等类型各自建立强类型模型与接口，不强行扩充影视 Work。封面获取通过可选的 `metadata.PosterProvider` 能力；暂不引入动态插件加载。

## 设计参考

| 参考项目 | 值得借鉴的设计 |
| --- | --- |
| [MoviePilot](https://github.com/jxxghp/MoviePilot) | 媒体识别、整理、刮削与媒体库刷新之间的工作流；用独立接口组合能力，而不是加入完整后台。 |
| [OpenList](https://github.com/OpenListTeam/OpenList)、[rclone](https://rclone.org/docs/) | 统一存储 Provider，避免让网盘厂商的接口渗入媒体逻辑；配置一次、按需执行，对写操作提供预览。 |
| [Auto_Symlink](https://github.com/shenxianmq/Auto_Symlink) | 媒体索引与原始文件分离，关注增量同步、元数据和孤立链接处理。后续若实现清理，应保留预览。 |
| [go-emby2openlist](https://github.com/AmbitiousJun/go-emby2openlist)、[embyExternalUrl](https://github.com/bpking1/embyExternalUrl) | 302 与传统代理的边界、播放器兼容性和播放请求治理。当前项目只提供直链解析，不接管 Emby API。 |
| [beets](https://beets.readthedocs.io/en/stable/reference/cli.html)、[FileBot](https://www.filebot.net/cli.html) | 面向任务的 CLI：单一入口与可组合的操作并存，识别不明确时停止而不是猜测。 |

以上是设计和用法上的参考，并不表示本项目已经实现这些项目的全部功能或依赖这些项目。

## 本地开发和构建

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o bin/strm ./cmd/strm
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o bin/strm.exe ./cmd/strm
```

GitHub Actions 工作流提供 Linux amd64/arm64、Windows amd64、macOS arm64 构建和包含同一份 Skill 的下载包；在 GitHub 上运行后才产生 Actions artifact，不自动发布 Release。
