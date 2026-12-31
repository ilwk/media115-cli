# media115-cli (working name)

面向个人自托管媒体库的轻量 Go CLI，配合已有 AI Agent 的 Skill 使用。

## 目标

- 管理用户已拥有或有权访问的 115 网盘媒体，不下载视频到本地。
- CLI 提供可组合、可测试的命令与 JSON 输出；Skill 负责工作流编排。
- 目录整理先预览、明确确认再批量移动或重命名；不默认删除原始文件。
- 同步本地 STRM、NFO、图片，通知 Emby / Jellyfin 刷新。
- 仅播放取址与 HTTP 302 跳转需要常驻模式；不内置 Web 管理台、AI 模型或视频转码。

## 设计参考

- [OpenStrm](https://github.com/indown/OpenStrm)：目录同步、批量整理、元数据协同。
- [巡影](https://github.com/fancydirty/mediary-scout)：自动化工作流、任务追踪。
- [TgtoDrive](https://wiki.tgtodrive.top/)：115 STRM 及播放链路。

第一版先验证已有媒体的入库、整理、生成 STRM 和直链闭环；暂未实现功能。

## 初始实现

使用 Go 标准库，无 Node/数据库依赖。`internal/drive.Provider` 隔离网盘读写及取址；当前适配 115 Open API，通过用户自行配置的 `MEDIA115_TOKEN` 授权。TMDB 使用 `TMDB_TOKEN`；现有盘搜通过 `PANSOU_URL`（可选 `PANSOU_TOKEN`）配置，不内置搜索服务。`MEDIA115_PLAY_SECRET` 为至少 32 字符的稳定随机密钥，保护 STRM 播放地址；只在服务上下文配置，不入库。CLI 默认不常驻，`serve` 是独立播放入口。

```sh
go build -o bin/media115 ./cmd/media115
bin/media115 --help
```

第一阶段：已有 115 作品目录 → TMDB 匹配 → 自动分类、季集计划 → 本地 STRM/NFO → 已有媒体服务器刷新。默认不移动或删除网盘原件；`apply --plan FILE --confirm` 在重新验证源文件后按配置的类型根目录批量移动，保留原文件名，全程不覆盖或删除文件。类型根目录配置为 `MEDIA115_ROOT_MOVIES`、`MEDIA115_ROOT_TV`、`MEDIA115_ROOT_ANIME`。分享转存和真实账号联调仍待完成。

扩展边界：`internal/search.Provider`（PanSou）、`internal/drive.Provider`（115）、`internal/metadata.Provider`（TMDB）。整理核心只消费统一 Work 与网盘 Entry，不读取供应商私有响应结构。替换供应商只需适配其接口及 CLI 的选择配置。
