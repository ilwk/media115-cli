# strm-go

**面向 AI Agent 的轻量云盘媒体管理工具。**

通过 CLI + Skill，将媒体搜索、转存、整理、刮削和 STRM 生成串成一条流程。你只需告诉 Agent 想看什么，视频保留在网盘，Emby 或 Jellyfin 负责展示和播放，本地仅保存 STRM、NFO 和海报。

## 名字由来

项目名来自流媒体链接文件 `.strm`（stream 的简写），也对应项目的四个核心步骤：

| | 步骤 | 功能 |
| --- | --- | --- |
| **S** | Search | 搜索媒体、识别作品与分类 |
| **T** | Transfer | 转存到指定网盘目录 |
| **R** | Refine | 整理文件、刮削元数据 |
| **M** | Map | 生成 STRM、同步媒体库 |

`go` 代表 Go 语言，CLI 命令为 `strm`。

## 特点

- **轻量部署**：Go 单二进制，标准库实现，无数据库、Web 后台或额外运行时。
- **Agent-first**：以 Skill 编排工作流，也支持独立调用 CLI；无需内置 AI 模型；可选极简搜索、转存 Web UI。
- **多 Provider 架构**：搜索、网盘和元数据独立适配，方便接入更多服务。
- **自动分类与整理**：根据作品信息生成目标目录与季集；先预览，再执行转存或移动。
- **STRM + 302**：本地保存索引和元数据，播放时解析网盘临时直链，避免视频经过中转服务或落地到本地。

## 支持的服务

| 类型 | 当前实现 |
| --- | --- |
| 搜索 | PanSou（盘搜） |
| 网盘 | 115（Cookie，含分享转存）、光鸭（Open API，自有文件） |
| 元数据 | TMDB |
| 媒体库 | Emby / Jellyfin |

## 快速开始

从源码安装（需要 Go 1.25 或更新版本）：

```sh
go install github.com/ilwk/strm-go/cmd/strm@latest
strm --help
```

1. 按[使用指南](docs/usage.md)配置网盘、TMDB、可选搜索服务及媒体服务器。
2. 将 [Skill](skills/strm-go/) 安装到你的 AI Agent，或直接使用 CLI。
3. 启动播放入口：

   ```sh
   strm serve
   ```

Agent 可按自然语言完成搜索、识别、转存、整理、生成 STRM 和媒体库刷新。其他 CLI 命令按需运行，完成后即退出。

想手动搜索、点击转存？设置 `STRM_GO_WEB_PASSWORD` 后运行 `strm serve --web`，打开本机 [http://127.0.0.1:8091](http://127.0.0.1:8091)；用户名 `strm`，密码为该环境变量。详见[使用指南](docs/usage.md#极简-web-ui)。

## 常用命令

| 命令 | 用途 |
| --- | --- |
| `strm search "片名"` | 搜索候选 |
| `strm import` | 按已识别的作品预览、确认入库 |
| `strm sync PLAN` | 生成 STRM、NFO、海报，可自动刷新媒体库 |
| `strm serve` | 运行播放跳转服务 |

完整命令见 `strm --help`，详细参数见 `strm <command> --help`。

## 文档

- [使用指南](docs/usage.md)：配置、导入已有媒体、分享转存、播放与刷新。
- [部署指南](docs/deployment.md)：systemd 与 NixOS 原生播放服务。
- [开发指南](docs/development.md)：Provider 架构、测试及跨平台构建。

## 项目灵感

本项目受到以下项目的启发（排名不分先后）：

- [TgtoDrive](https://github.com/walkingddd/TgtoDrive)
- [OpenStrm](https://github.com/indown/OpenStrm)
- [SmartStrm](https://github.com/Cp0204/SmartStrm)
- [巡影](https://github.com/fancydirty/mediary-scout)
- [MoviePilot](https://github.com/jxxghp/MoviePilot)
- [OpenList](https://github.com/OpenListTeam/OpenList)
- [rclone](https://github.com/rclone/rclone)
- [Auto_Symlink](https://github.com/shenxianmq/Auto_Symlink)
- [go-emby2openlist](https://github.com/AmbitiousJun/go-emby2openlist)
- [embyExternalUrl](https://github.com/bpking1/embyExternalUrl)

感谢这些项目的探索与实践。115 播放接口编码参考 OpenStrm，其许可及相关第三方声明见 [third-party](third-party/)。

## 开发状态

当前为早期版本。核心流程已通过模拟接口测试，Linux / Windows x64 编译通过；真实 115、光鸭、PanSou、TMDB、Emby/Jellyfin 尚未完成联调。光鸭暂不支持分享转存；暂不支持自动续期、字幕同步、非明确季集编号、全库增量监听、订阅追更或音乐管理。

仅用于管理有权访问的媒体，不提供视频资源。
