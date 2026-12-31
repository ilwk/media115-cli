# strm-go 精简重构执行计划

> P0–P2 已完成（提交 `9c48540`）。下文保留原始执行计划供回顾；后续 115 单 Cookie 与光鸭适配的当前配置、命令以 [使用指南](docs/usage.md) 为准。

## 给执行 AI 的任务

在 `strm-go` 仓库完成 P0、P1 和 P2，直接修改源码、测试和文档，验证后交付。用户希望普通用户少填配置、Agent 少做重复操作、维护者只需在一处修改同一条业务规则。

**项目处于开发阶段，允许破坏性变更。** 每个操作只提供一套调用方式。删除旧命令、参数别名、配置回退、旧计划推断逻辑以及专门维护它们的测试。旧计划由当前 CLI 重新生成。省去过渡期、弃用提示、兼容层和迁移工具。源码、测试、帮助、示例和 Skill 在同一轮切换。

项目使用 Go 1.25+ 标准库，单二进制。搜索用 PanSou，网盘用 115，元数据用 TMDB。Agent Skill 编排任务，`serve` 是唯一常驻服务。本轮范围是仓库内开发与本地模拟验证。

### 接手现有工作

本机仓库位于 `/home/ops/workspace/strm-go`。计划编写时，`main` 的 HEAD 是 `afcff46`，以下 7 个文件有未提交改动。

- `cmd/strm/main.go`、`cmd/strm/workflow.go`
- `internal/library/apply.go`、`internal/library/receive.go`、`internal/library/library.go`
- `internal/library/apply_test.go`、`internal/library/receive_test.go`

先读 `git status --short --branch`、`git diff`、`git diff --cached` 和当前源码。基于现有工作继续，保护其他人的修改。若拿到的是干净克隆，按下文目标补齐缺少的行为。下文源码路径均相对仓库根目录。

本机已初步实现默认播放地址、单一网盘总目录、移动与转存共用计划复核及目录分组、NFO 和海报共用作品路径。沿用这些成果。草稿中为旧分类目录和空 `source_kind` 留出的分支也在本次删除范围内。新行为只做过临时模拟验证，需补正式测试。

## P0　确定唯一接口，删除冗余入口

### 1. CLI 最终形态

```text
strm search [--provider KIND] TITLE
strm identify TITLE
strm list [--share-file FILE] FOLDER_ID
strm import --work movie:ID|tv:ID [--share-file FILE] FOLDER_ID
strm import --confirm [--share-file FILE] PLAN
strm sync [--output DIR] [--base URL] [--no-refresh] PLAN
strm serve [--listen ADDRESS]
strm refresh [--url URL]
```

`import` 分预览和确认两个阶段。选项放在位置参数之前。`strm --help` 列出全部命令，`strm <command> --help` 给出该命令的具体用法。业务数据以 JSON 写到 stdout，错误写到 stderr。

- 删除 `plan`、`share-plan`、`apply`、`receive` 四个 CLI 分支。预览统一走 `import --work`，执行统一走 `import --confirm`。两种来源确认成功后都输出可同步的自有文件计划。移动与转存各自的底层实现仍承担实际网盘操作。
- 将 `share-list` 合入 `list --share-file FILE FOLDER_ID`。自有目录与分享目录都显式给出文件夹 ID。
- 删除 `--query`、`--folder`、`--plan` 的参数别名和双路解析。标题、目录 ID 和计划路径直接使用位置参数。删除 `--tmdb`、`--type`、`--id`，作品使用 `--work` 一次表达类型与 ID。
- 当前每类服务只有一个实现，删除只可选一个实现的 `--drive`、`--source`。`search --provider` 是 PanSou 搜索结果的网盘类型过滤器，默认 `115`，有实际筛选用途。
- 将帮助合成一份命令清单，移除 `help --all` 和重复的帮助分发。删除仅服务于已移除入口的类型、辅助函数、报错、文案与测试。未知命令和参数统一交给常规解析错误处理。

### 2. JSON 计划只采用当前结构

`source_kind` 在 JSON 中必填，去掉 `omitempty` 和空字符串回退。读入时检查必需的来源、作品和文件信息，缺失或非法时明确提示重新生成。按下表决定哪些操作可用。

| `source_kind` | `import --confirm` | `sync` |
| --- | --- | --- |
| `owned` | 复核后移动，输出自有文件计划 | 可直接同步 |
| `share` | 需提供 `--share-file`，转存并验证后输出 `received` 计划 | 拒绝并提示先确认转存 |
| `received` | 拒绝重复入库 | 可直接同步 |
| 缺失、空值或未知值 | 写入前拒绝 | 写入前拒绝 |

检查 `readPlan`、`executeImport`、`library.Apply`、`library.Receive` 和 `WriteSTRM`，让同一条规则只有一个定义。输入类型错误、缺少确认、来源与分享文件不匹配时，在创建目录、移动、转存或本地写入前停止。计划只保存业务数据，凭据和分享口令留在原来的私有输入中。

### 3. 同机基础配置只填四项

```dotenv
STRM_GO_115_TOKEN=
TMDB_TOKEN=
STRM_GO_PLAY_SECRET=
STRM_GO_LIBRARY_DIR=/media
```

这四项覆盖从自有网盘目录识别、生成 STRM 到同机播放的完整路径。每个命令只校验自身所需的配置，帮助可在空环境下使用。

| 场景 | 配置规则 |
| --- | --- |
| 搜索 | `search` 使用 `PANSOU_URL` 和可选 `PANSOU_TOKEN`。 |
| 识别与预览 | `identify` 和作品预览使用 TMDB。自有目录读取使用 115 Token，分享读取使用同一账号 Cookie。预览可在尚未配置目标目录时完成。 |
| 云端整理 | 唯一目录配置是 `STRM_GO_115_ROOT`，填写非零的 115 文件夹 ID。确认转存还需 `STRM_GO_115_COOKIE` 和自有网盘访问凭据。 |
| 本地同步 | `--output` 优先于 `STRM_GO_LIBRARY_DIR`，两者均缺失时提示用户指定输出目录。 |
| 播放 | `--base` > `STRM_GO_PLAY_URL` > `http://127.0.0.1:8091`。默认值与 `serve` 共用一处地址定义。跨主机、容器或自定义端口时显式填写可达地址。 |
| 播放服务 | `serve` 使用 115 Token 和与 `sync` 一致的稳定随机签名密钥，至少 32 个字符。`--listen` 控制绑定地址。 |
| 媒体库刷新 | 配齐 `MEDIA_SERVER_URL` 与 `MEDIA_SERVER_TOKEN` 后自动刷新。`--no-refresh` 跳过刷新及其相关校验。只填 URL 时在写文件前提示缺少 Token。独立 `refresh` 允许用 `--url` 指定目标。 |

删除 `STRM_GO_115_ROOT_MOVIES`、`STRM_GO_115_ROOT_TV`、`STRM_GO_115_ROOT_ANIME` 及动态拼接分类变量名的逻辑。删除 `Destination.IncludeCategory` 双模式分支。若 `Destination` 只剩 ID，直接传入已校验的总目录 ID。所有云端整理统一走 `总目录 / 分类 / 作品 / 可选季目录`。

本轮使用环境变量、命令参数和内置默认值。私有环境文件由运行环境加载。`config.yaml` 等到有多套 Provider 组合或复杂分类规则的实际需求时再评估。`--confirm` 只对当次审阅的计划生效。

## P1　精简代码和入库流程

1. 简化 CLI 依赖。用轻量结构体持有当前网盘、元数据与搜索接口，测试注入假实现。删除只存一个实例且仅用于已移除参数的注册表。将预览、执行、同步改成清晰的方法，减少 `runWithProviders` 和 `previewImport` 中的长参数列表。
2. 合并重复流程。`list` 与 `import` 共用分享输入读取和能力检查。`import` 预览只读。确认时重新扫描，按文件 ID 复核分类、属性、相对路径及重复项。分享文件的哈希或大小缺失时，在创建目录前停止。
3. 统一分类。由 `Work.Category()` 生成 `Movies`、`TV` 或 `Anime`。确认时按需创建或复用本次分类。多季剧只解析一次作品目录。保护无效总目录、源目标重合、同名目录歧义等情况。自有作品预览排除整盘根目录，分享根目录 `0` 可供明确选定的单部作品使用。
4. 共用分组与冲突预检。全部批次通过检查后再开始第一笔文件移动或转存。移动按文件 ID 核验，转存按名称、SHA1、大小及自有播放 ID 核验。复用完全一致的文件。对已位于目标目录、列表暂时缺失的文件，避免重复移动。只重试查询，失败写请求交由用户检查目标后决定下一步。
5. 清理冗余。确认调用点后移除仅返回标题的 `Work.Display()`、未使用的 `drive.Provider.Rename` 及其占位实现。在 `internal/library` 包内按计划扫描、播放跳转、本地输出梳理职责。复用 `Plan.workDir()`，让 NFO 和海报使用同一作品目录。
6. 仅合并语义一致的 HTTP 逻辑。保证各服务的超时、响应大小限制、重定向策略及鉴权隔离。避免重复解析同一次刷新请求的地址。

## P2　让文档、Skill 和测试使用同一套入口

更新 `README.md`、`.env.example`、`docs/usage.md`、`skills/strm-go/SKILL.md` 和 CLI 帮助。检查开发及部署文档中的相关引用。示例先列四项基础配置，其余按功能分组注释。说明同机默认值、跨机播放、单一总目录和分享 Cookie 的使用条件。

下面三个流程用于编写文档和模拟测试。示例 ID 为虚构值。Agent 先识别作品、检查目录、审阅计划，获得当次网盘写入授权后才使用 `--confirm`。搜索、识别或季集映射出现歧义时先核实。

**已有网盘文件，直接生成本地媒体库**

```sh
strm identify 'Example'
strm list 123
strm import --work tv:456 123 > plan.json
strm sync plan.json
```

**需要先整理已有网盘文件时，在上面的预览后执行**

```sh
strm import --confirm plan.json > owned.json
strm sync owned.json
```

**分享转存，使用用户私下提供的分享文件**

```sh
strm list --share-file share.json 0
strm import --work movie:456 --share-file share.json 123 > preview.json
strm import --confirm --share-file share.json preview.json > owned.json
strm sync owned.json
```

### 验收用例

复用 `cmd/strm/workflow_test.go`、`internal/library/*_test.go` 的模拟网盘和 `httptest`。使用临时目录与虚构凭据。删除针对旧入口成功执行、旧计划回退及分类配置优先级的断言，按下表覆盖新行为。

| 场景 | 通过条件 |
| --- | --- |
| 命令与帮助 | 默认帮助列出全部业务命令，文档示例按实际解析规则运行。缺参、多余参数、错误选项和缺失确认均在写操作前失败。 |
| 本地最短路径 | 清空网盘总目录和播放 URL，预览后直接同步。STRM 指向默认地址，NFO 位置正确，网盘写入次数为零。 |
| 显式覆盖 | 验证默认地址、环境变量、`--base` 以及环境输出目录与 `--output`。各场景使用独立临时目录。 |
| 单一总目录 | 电影、多季剧、动画分别归类。按需创建，重用已有分类，重复转存复用相同文件。空目标与 `0` 在写入前失败。 |
| 计划状态 | 覆盖上面的 `source_kind` 表，包括缺失、空值和未知值。顺序变化可执行，篡改路径、重复 ID、来源变更或分享缺少哈希时零写入。 |
| 跨批次冲突 | 第二季冲突时第一季也没有移动或转存。失败写请求只发一次。成功转存返回自有文件 ID，原始预览计划可供复核。 |
| 播放与刷新 | 有效签名返回 302，篡改后返回 403。验证自动刷新、跳过刷新与配置错误提前返回。 |

### 最终检查与交付

对改动的 Go 文件运行 `gofmt`。使用 Go 1.25 或更高版本。本机若 PATH 缺少 Go，可临时使用 Nix store 中已有的工具链。

```sh
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go vet ./...
git diff --check
CGO_ENABLED=0 go run ./cmd/strm --help
CGO_ENABLED=0 go run ./cmd/strm list --help
CGO_ENABLED=0 go run ./cmd/strm import --help
CGO_ENABLED=0 go run ./cmd/strm sync --help
```

检查命令注册、环境变量读取、JSON 解析分支、帮助、示例、Skill 与测试，清掉已删除接口的残留。参照 `docs/development.md` 用临时输出目录验证 Linux 和 Windows amd64 构建。交付时说明实际删减、最终用法、最小配置、测试与构建结果，以及仍需真实服务验证的部分。
