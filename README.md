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
