# AI 教师黑板 0.2.2

AI 教师黑板把 Agent 写出的结构化教学内容变成可播放的板书课堂，同时持久保存课程蓝图、检查答案、概念掌握度、错题、练习、闪卡、学习计划与学员画像。当前版本对齐了 [dsh-aha-tutor](https://github.com/BaronCyrus/dsh-aha-tutor) 的核心学习路径，并保留 Syntropy Plugin Platform V2 的原生 ShadowRoot 客户端、能力网关和本地 SQLite 数据源。

## 学习闭环

- 首页学习目标。支持定制课程、讲概念、陪解题、图形解释、长文档消化和两分钟短片等入口，并接收文本附件。
- 课程蓝图。课程按单元、讲次和大纲条目组织，界面显示总时长、讲次进度、下一讲和已关联的课堂。
- 白板课堂。板书支持标题、段落、公式、列表、表格、代码、重点提示与受限 SVG，包含字幕、步骤播放、语音朗读、目标与课堂记录。
- 理解检查。选择、填空、数字、简答和过程题保留置信度与提示次数。简答和过程题进入老师复核队列。
- 概念掌握与错题。每次评分会更新概念掌握状态，错误答案进入错题本，次日再答对后解除。
- 独立练习。练习集可关联课程和讲次，提交后保存尝试记录，老师可以查询待复核记录并给出反馈。
- 间隔复习。闪卡使用复习评级安排下一次到期日。
- 学习计划。按课程截止日期、每周学习时间、学习日、未完成讲次、错题和到期闪卡生成日程。
- 资料与画像。课程材料和讲次来源汇总到资料页，学习目标、偏好、优势与待加强项持久保存在画像页。

## 界面

左侧导航包含首页、我的课程、练习与复习、学习计划、资料、我的画像和回到课堂。首页、课程详情、课堂和练习运行器都直接挂载到客户端 ShadowRoot，通过 `context.call(method, params)` 调用插件服务。

页面请求会写入 `agent_requests`。首页“开始”、示例课程、课堂“举手提问”、“换个讲法”和“订正”会先持久化请求，再通过任务绑定的 `context.agent.sendMessage()` 直接派发给当前 Agent。消息可以同时携带插件 UI 选择的文件作为原生任务附件。Agent 读取队列、完成写入后将请求标记为完成。

本插件不在进程内直接调用模型。实际备课、讲解、订正和复核由当前插件任务绑定的 Agent 完成，UI 负责收集目标与附件、派发请求并展示持久化结果。

## 数据与版本

默认数据库位于：

```text
SYNTROPY_PLUGIN_DATA_DIR/teacher.db
```

数据库 schema 为 2。从 0.1.x 打开旧数据库时会自动添加课程、练习、闪卡、画像和请求表，并为既有讲次补上课程关联字段。旧版按 `courseTitle` 与 `unitTitle` 分组的讲次仍会显示在课程列表中。

插件使用 WAL、外键、busy timeout 和单写者约束。课程、练习、闪卡与课堂数据写入同一个长期保存的数据目录。

## 目录

```text
plugins/ai-teacher-board/
  agent.md                       # 绑定 Agent 的操作规范与请求处理流程
  cmd/ai-teacher-board/          # stdio JSONL 服务入口
  internal/course/               # 课程蓝图模型
  internal/practice/             # 练习集与公开题面
  internal/flashcard/            # 闪卡与间隔复习调度
  internal/workbench/            # 学员画像与 Agent 请求
  internal/lesson/               # 讲次、板书与评分
  internal/mastery/              # 概念掌握度更新
  internal/service/              # teacher.* 方法
  internal/storage/sqlite/       # SQLite 持久化与迁移
  ui/                            # ShadowRoot 客户区、模板与样式
  syntropy.plugin.yaml           # V2 清单和 Agent 工具声明
```

## 本地验证

在插件目录执行：

```powershell
node --check ui/template.js
node --check ui/app.js
node --check ui/client.js

$env:GOTMPDIR = (Resolve-Path .tmp\go-build).Path
$env:GOCACHE = (Resolve-Path .tmp\go-cache).Path
gofmt -l .
go vet ./...
go test ./...
```

在插件仓库根目录执行：

```powershell
node tools/plugins.mjs verify
node tools/plugins.mjs build
```

构建产物位于：

```text
dist/ai-teacher-board-0.2.2.syp
```

## Agent 方法

| 方法 | 用途 |
| --- | --- |
| `teacher.status` | 数据库 schema、讲次、课堂、待复核和错题统计 |
| `teacher.sample_create` | 创建内置勾股定理示例讲次 |
| `teacher.course_create` / `course_update` / `course_get` / `course_list` | 课程蓝图与进度 |
| `teacher.dashboard` | 首页课程、继续学习、今日安排、错题、闪卡和待办 |
| `teacher.lesson_create` / `lesson_append` / `lesson_get` / `lesson_list` / `lesson_export` | 讲次内容与 Markdown 讲义 |
| `teacher.session_start` / `session_current` / `session_get` / `session_advance` / `session_seek` | 课堂启动、恢复与推进 |
| `teacher.session_answer` / `answer_review` | 提交检查与老师复核 |
| `teacher.practice_create` / `practice_list` / `practice_start` | 独立练习 |
| `teacher.practice_answer` / `practice_attempt_list` / `practice_review` | 提交、发现并复核练习 |
| `teacher.flashcard_create` / `flashcard_list` / `flashcard_review` | 闪卡与间隔复习 |
| `teacher.mistakes_list` / `mastery_list` | 错题本与概念掌握度 |
| `teacher.plan_get` | 学习计划 |
| `teacher.profile_get` / `profile_update` | 学员画像 |
| `teacher.request_create` / `request_list` / `request_update` | UI 学习请求队列 |
| `teacher.library_list` | 课程材料与讲次来源 |

## 请求示例

创建课程、讲次、练习、闪卡和请求的完整字段见 [agent.md](agent.md)。所有批量写入支持 `idempotencyKey`，重复调用会返回同一份持久化结果。

练习题面和讲次课堂视图不会向客户端返回私有答案或解析。老师 Agent 通过授权方法读取完整内容并在复核时提供反馈。

## 当前边界

- 插件不内置模型、教材解析器或联网检索器。备课与复核依赖绑定 Agent，联网资料取决于该 Agent 可用的连接与工具。
- 本地语音朗读使用系统 `SpeechSynthesis`。环境不支持语音时仍可播放板书并阅读字幕。
- 首页附件读取上限为 250 KB 的单文件，文本内容最多保留 200 KB。二进制文件只保存名称、类型和大小，不做 OCR。
- 当前没有课程删除、答案历史覆写或内置示例课程导入接口。新增内容通过追加和方法化写入保留既有学习证据。
