# AI 教师黑板（Plugin Platform V2 示例）

一个独立运行的持久化 AI 课堂插件。它把 Agent 写出的教学内容变成可播放的黑板课堂，并把课程、答题、掌握度和错题保存在插件自己的 SQLite 数据库中。

![AI 教师黑板工作台](docs/workbench.jpg)

这个插件基于 Plugin Platform V2 独立运行，使用自己的进程、Capability、静态 UI 和持久化数据库。

## 能做什么

- 结构化课程与板书步骤：标题、段落、要点、公式、列表、表格、代码和经过白名单校验的 SVG。
- 可恢复课堂：当前步骤、已完成答案和课堂事件都持久化，进程重启后继续原位置。
- 随堂检查：选择、填空、数字、简答和过程题；数字支持分数、容差和单位。
- 置信度与提示证据：答题时可记录“很确定 / 有点犹豫 / 猜的”，掌握度会区分自信错误和猜测正确。
- 简答与过程题复核：先保存为待复核，教师 Agent 通过 `teacher.answer_review` 给出最终判定。
- 知识点掌握：使用带 slip/guess 调整的 Bayesian Knowledge Tracing，并给出继续、复习或补救建议。
- 错题本：错误答案自动进入错题本，次日可回练；之后答对才会解决。
- Agent 追加讲解：`teacher.lesson_append` 追加旁支回答、换讲法或订正，不改写已有步骤。
- 课程库与 Markdown 导出。
- 独立沙箱 UI：黑板播放、系统语音朗读、字幕、前后导航、课程库、掌握度和错题本。

UI 和 Agent 使用同一套服务方法。UI 只能通过 Syntropy V2 Capability Gateway 调用它被授权的插件能力。

## 目录

```text
plugins/ai-teacher-board/
  cmd/ai-teacher-board/           # stdio JSONL 插件进程
  internal/lesson/                # 模型、判分、Markdown
  internal/mastery/               # Bayesian Knowledge Tracing
  internal/service/               # 稳定的 teacher.* 方法
  internal/storage/sqlite/        # 单写者持久化与事务
  ui/                             # 静态沙箱工作台
  syntropy.plugin.yaml
```

## 数据与恢复

数据默认位于：

```text
SYNTROPY_PLUGIN_DATA_DIR/teacher.db
```

V2 Node 运行时会让同一 installation 的各代实例共享这个目录。数据库启用 WAL、foreign keys、busy timeout 和单连接写者，并在启动时拒绝高于插件支持版本的 schema。

关键事务保证：

- 课程创建、追加和课堂创建都有幂等键。
- 答案由 `(session, check, answerKey)` 唯一约束保底去重。
- 推进使用 `expectedIndex` 乐观并发控制，旧页面不能覆盖新进度。
- 有随堂检查的步骤默认必须提交答案后才能前进。
- 追加旁支后仍用 `currentStepId` 定位原课堂位置，不因播放顺序重排而丢失进度。
- 重启后恢复的仍是同一课程、课堂、答卷、掌握度和错题记录。

## 构建与验证

在仓库根目录：

```powershell
$env:GOSUMDB='sum.golang.org'
go test -race ./plugins/ai-teacher-board/... -count=1
go test ./integration/pluginv2e2e -run AITeacherBoard -count=1 -v
```

跨平台编译：

```powershell
$env:CGO_ENABLED='0'
$env:GOOS='windows'; $env:GOARCH='amd64'; go build -trimpath -o bin/windows-amd64/ai-teacher-board.exe ./plugins/ai-teacher-board/cmd/ai-teacher-board
$env:GOOS='linux'; $env:GOARCH='amd64'; go build -trimpath -o bin/linux-amd64/ai-teacher-board ./plugins/ai-teacher-board/cmd/ai-teacher-board
$env:GOOS='darwin'; $env:GOARCH='arm64'; go build -trimpath -o bin/darwin-arm64/ai-teacher-board ./plugins/ai-teacher-board/cmd/ai-teacher-board
```

将三个平台二进制、`syntropy.plugin.yaml` 和 `ui/` 放入同一个发布目录后：

```powershell
go run ./plugin_platform/cmd/syntropy-plugin pack --source <release-dir> --output ai-teacher-board.syp
go run ./plugin_platform/cmd/syntropy-plugin verify --input ai-teacher-board.syp
```

## Agent 工具

| 方法 | 用途 |
| --- | --- |
| `teacher.status` | 健康、schema 与学习统计 |
| `teacher.sample_create` | 幂等创建内置勾股定理示例 |
| `teacher.lesson_create` | 创建结构化课程 |
| `teacher.lesson_append` | 追加讲解、旁支或订正 |
| `teacher.lesson_list` / `lesson_get` | 查询课程 |
| `teacher.session_start` / `session_current` / `session_get` | 开始、恢复和读取课堂 |
| `teacher.session_advance` / `session_seek` | 前进或回看步骤 |
| `teacher.session_answer` | 幂等提交答案 |
| `teacher.answer_review` | 复核简答/过程题 |
| `teacher.mistakes_list` | 查询错题与到期状态 |
| `teacher.mastery_list` | 查询知识点掌握度与建议 |
| `teacher.lesson_export` | 导出 Markdown 讲义 |

### 创建课程

```json
{
  "idempotencyKey": "geometry-pythagoras-001",
  "lesson": {
    "title": "勾股定理",
    "courseTitle": "初中几何",
    "unitTitle": "三角形",
    "summary": "从图形理解 a²+b²=c²",
    "language": "zh-CN",
    "objectives": ["理解几何意义", "会求斜边"],
    "concepts": [{"id": "pythagorean-theorem", "label": "勾股定理"}],
    "steps": [
      {
        "id": "s1",
        "title": "看图形",
        "say": "两条直角边的平方和等于斜边的平方。",
        "goal": 1,
        "conceptIds": ["pythagorean-theorem"],
        "ops": [
          {"type": "title", "text": "勾股定理"},
          {"type": "math", "tex": "a^2+b^2=c^2"}
        ],
        "check": {
          "id": "check-1",
          "kind": "number",
          "prompt": "直角边为 6 和 8 时，斜边是多少？",
          "answer": 10,
          "hints": ["先分别平方"],
          "explanation": "36 + 64 = 100，所以 c = 10。",
          "conceptIds": ["pythagorean-theorem"]
        }
      }
    ]
  }
}
```

### 追加旁支讲解

```json
{
  "lessonId": "les-...",
  "idempotencyKey": "aside-answer-001",
  "steps": [{
    "id": "aside-1",
    "say": "你问的是为什么要平方，而不是直接相加。",
    "ops": [{"type": "note", "text": "平方把长度关系变成面积关系。"}],
    "aside": {"anchorStepId": "s1", "kind": "question"}
  }]
}
```

### 提交答案

```json
{
  "sessionId": "ses-...",
  "checkId": "check-1",
  "answer": "10 cm",
  "answerKey": "attempt-001",
  "confidence": "sure",
  "hintsUsed": 0
}
```

`confidence` 可为 `sure`、`unsure`、`guess` 或空。简答和过程题会返回 `needsReview: true`，教师 Agent 再调用：

```json
{
  "answerId": "ans-...",
  "correct": true,
  "feedback": "推导完整，结论正确。"
}
```

## 内容约束

- 单个课程最多 200 个源步骤，每步最多 48 个板书操作。
- SVG 只接受无脚本、无外部资源、无事件属性的白名单几何元素。
- `choice` 至少两个选项，答案可写选项文本、从 0 开始的数字或字母。
- `number` 支持小数、负数和 `1/2` 形式，`tolerance` 可选。
- `blank` 的答案可为字符串数组，表示可接受的多个写法。
- `short` 与 `work` 不向学生页面泄露参考答案和解析，提交后进入复核队列。

- V2 工作台通过 `app://plugin-v2-view` 提供页面，Chromium 不支持该自定义协议加载 ES module。`ui/app.js` 必须保持为带 `defer` 的经典脚本；需要拆分的代码应打包成单个经典脚本。

## 设计参考

交互功能参考了开源 [dsh-aha-tutor](https://github.com/BaronCyrus/dsh-aha-tutor) 的课堂、置信度检查和掌握度思路。本实现是 Syntropy Plugin Platform V2 的独立 Go 插件，没有复用它的运行时代码。

## 已知边界

- 课程内容由 Agent 或其他调用方提供。插件不联网生成讲义，也不调用外部大模型。
- 黑板语音使用操作系统 `SpeechSynthesis`；不支持语音环境时仍会播放逐笔板书和字幕。
- 当前版本不提供删除课程或覆盖历史答案的接口。教学内容采用追加方式，答题历史保留用于掌握度和错题判断。
