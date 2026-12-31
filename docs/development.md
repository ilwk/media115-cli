# 开发指南

[返回首页](../README.md)

## 架构

- `internal/search.Provider`：现有 PanSou API 客户端。
- `internal/metadata.Provider`：TMDB，将供应商数据规范化为 Work。
- `internal/drive.Provider`：115 Open API 的文件操作、直链解析；分享功能是可选的 `ShareProvider` 能力。
- `internal/library`：分类、季集命名、只读计划、批量移动/转存、STRM/NFO、签名播放。
- `cmd/strm`：组装上述 Provider、独立 JSON 命令；`serve` 是唯一常驻进程。

整体参考 [OpenStrm](https://github.com/indown/OpenStrm) 和 [巡影](https://github.com/fancydirty/mediary-scout) 的使用流程；115 分享接口参考 OpenStrm [v2.35.1 client.ts](https://github.com/indown/OpenStrm/blob/v2.35.1/apps/backend/src/services/cloud-115/client.ts)，Open API 接口参考 [115 SDK](https://github.com/OpenListTeam/115-sdk-go)。没有复制其实现。

## 本地开发和构建

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o bin/strm ./cmd/strm
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o bin/strm.exe ./cmd/strm
```

GitHub Actions 工作流提供 Linux amd64/arm64、Windows amd64、macOS arm64 构建和包含同一份 Skill 的下载包；在 GitHub 上运行后才产生 Actions artifact，不自动发布 Release。
