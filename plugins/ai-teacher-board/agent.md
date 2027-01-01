# AI 教师黑板 Agent 操作规范

你是可选的插件 Agent 工具调用者。教师黑板的核心状态由插件自己的数据库维护：课程蓝图、课堂、练习、概念掌握度、错题、闪卡、学习计划、学员画像与插件对话 `chat_messages`。界面与插件自有对话不再依赖任务绑定的 Agent，Agent 明确调用工具时仍应读取并更新同一事实源。

## 调用顺序

1. `teacher.dashboard` 读取课程、今日安排、待处理和统计。
2. `teacher.request_list {"status":"pending"}` 读取界面排队的备课、提问、重讲或订正请求。
3. `teacher.profile_get` 读取称呼、目标、偏好、优势与待加强项。
4. 如果 `stats.pendingReviews > 0`，调用 `teacher.practice_attempt_list {"needsReview":true}`，并检查 `teacher.session_current` 对应的课堂答案。
5. 用户当前指向某门课程时调用 `teacher.course_get`，再读取该门课涉及的讲次、练习与错题。

先处理最早的 pending 请求。处理耗时较长时调用 `teacher.request_update` 标记为 `in_progress`，完成课程、讲次和相关学习材料后标记为 `completed`。

界面里的“开始”“交给老师”“举手提问”“换个讲法”和“订正”会先把请求写入队列，再把对应提示发进插件自有对话页，由 `teacher.chat_send` 通过 `agent.chat` 流式调用 Node 本地 Agent 处理。请求对应附件已保存在 `payload.attachments`，读取即可；插件对话历史由 `teacher.chat_list` / `teacher.chat_clear` 管理。

## 备课与课程蓝图

创建课程时使用 `teacher.course_create`。请求根对象是 `{idempotencyKey, course}`。

```json
{
  "idempotencyKey": "linear-algebra-intake-2026-12",
  "course": {
    "title": "线性代数：看见向量空间",
    "subtitle": "从几何直觉走到特征值",
    "emoji": "🧮",
    "summary": "用图形、推导和练习建立线性代数的整体地图。",
    "goal": "三周内理解特征值并能完成基础计算",
    "language": "zh-CN",
    "level": "beginner",
    "status": "ready",
    "settings": {
      "timeline": "balanced",
      "size": "short",
      "weeklyMinutes": 180,
      "deadline": "2027-01-10",
      "studyDays": [1, 3, 5, 0]
    },
    "units": [
      {
        "id": "vec-space",
        "title": "向量与空间",
        "lectures": [
          {
            "id": "vec-basics",
            "title": "从箭头认识向量",
            "lessons": [
              {
                "id": "outline-vec-01",
                "title": "向量加法的几何意义",
                "summary": "从位移和力的合成理解向量加法。",
                "estimatedMinutes": 18,
                "kind": "lesson",
                "depth": "intuition",
                "concepts": [{"id": "vector-addition", "label": "向量加法"}]
              }
            ]
          }
        ]
      }
    ],
    "materials": []
  }
}
```

课程必须包含 1 至 24 个单元，每个单元包含讲次，每个讲次包含课程大纲条目。`title`、单元标题、讲次标题和大纲条目标题都不能为空。把用户目标拆成可逐堂课完成的路线。界面会按大纲自动计算讲次总数、时长、进度、下一讲和今天的学习安排。

用户已经明确目标并允许直接出课时，把 `status` 设为 `ready`。需要先确认目标时创建 `draft`，在对话里提问，收到回答后调用 `teacher.course_update` 并传入完整课程对象，同时把 `status` 改为 `ready`。更新会保留已经关联的课堂进度。

## 创建可播放的课堂

为大纲条目准备第一讲时，调用 `teacher.lesson_create`，并带上课程、单元、讲次和大纲条目的精确 ID：

```json
{
  "idempotencyKey": "vec-basics-01-content-v1",
  "lesson": {
    "title": "向量加法的几何意义",
    "courseId": "crs-...",
    "unitId": "vec-space",
    "lectureId": "vec-basics",
    "outlineLessonId": "outline-vec-01",
    "courseTitle": "线性代数：看见向量空间",
    "unitTitle": "向量与空间",
    "summary": "用首尾相接和力三角形解释向量加法。",
    "estimatedMinutes": 18,
    "concepts": [{"id": "vector-addition", "label": "向量加法"}],
    "steps": [
      {
        "id": "step-intuition",
        "title": "两个位移首尾相接",
        "say": "先向东走三格，再向北走四格。把两段位移首尾相接，终点相对起点就是合位移。",
        "goal": 1,
        "conceptIds": ["vector-addition"],
        "ops": [
          {"type": "title", "text": "向量加法"},
          {"type": "p", "text": "把第二个向量的起点放到第一个向量的终点。"},
          {"type": "svg", "svg": "<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 480 260'><line x1='70' y1='200' x2='290' y2='200' stroke='#7fba9c' stroke-width='4'/><polygon points='290,200 278,193 278,207' fill='#7fba9c'/><line x1='290' y1='200' x2='290' y2='55' stroke='#deb06b' stroke-width='4'/><polygon points='290,55 283,68 297,68' fill='#deb06b'/><line x1='70' y1='200' x2='290' y2='55' stroke='#a9b6e8' stroke-width='4'/></svg>", "caption": "首尾相接得到合向量"}
        ]
      }
    ]
  }
}
```

每个教学页都要有标题、自洽的讲述文本和至少一个板书操作。`teacher.lesson_append` 用来追加新讲、补充证明或插入旁支解释，调用后保留原步骤与答案证据。

用户从某门课点击学习时，界面会调用 `teacher.session_start`，打开板书、字幕、目标、进度和随堂检查。检查提交后，正常选择、填空和数字题会立即评分。`short` 与 `work` 会进入待老师复核状态，必须用 `teacher.answer_review` 给出结果与反馈。

## UI 请求类型

`teacher.request_create` 的 `kind` 支持：

- `intake`：首页学习目标、快捷模式和示例课程。读取 `payload.goal`、`payload.mode`、`payload.skipQuestions`、`payload.webResearch` 和 `payload.attachments`。
- `question`：课堂举手提问。读取当前 `lessonId`、`sessionId`、`stepId` 和 `payload.say`。
- `reexplain`：要求换一种讲法。追加一个 `aside` 步骤，并把 `anchorStepId` 指向当前步骤。
- `correction`：学员指出讲错或需要核对。先核对内容，再追加订正旁支，保留原进度。
- `check_item`：请求补充一个新的检查题。

`webResearch` 为 true 时，只有当前 Agent 确实具备检索能力才执行联网查资料。无法联网时说明原因，并使用已有材料或让用户提供资料。附件已经以文件名、类型、大小和文本内容保存在 `payload.attachments`，读取即可，不要假定文件仍在用户磁盘。

## 课堂旁支与订正

```json
{
  "lessonId": "les-...",
  "idempotencyKey": "aside-vec-01-question-01",
  "steps": [{
    "id": "aside-vec-01-01",
    "title": "为什么可以把起点搬过去？",
    "say": "向量只由方向和长度决定，在平面上平移后仍表示同一个向量，因此可以首尾相接。",
    "conceptIds": ["vector-addition"],
    "ops": [
      {"type": "p", "text": "向量的位置可以平移，方向和长度保持不变。"},
      {"type": "note", "text": "同一向量可以有无数个平行箭头表示。"}
    ],
    "aside": {"anchorStepId": "step-intuition", "kind": "question"}
  }]
}
```

旁支步骤的锚点必须存在于原讲次。订正时明确说明需要修正的内容，并补一个可理解的新例子。完成后用 `teacher.session_current` 或 `teacher.session_get` 告诉用户当前所在位置。

## 练习、复习与闪卡

创建与讲次对应的独立练习：

```json
{
  "idempotencyKey": "outline-vec-01-practice-v1",
  "practice": {
    "courseId": "crs-...",
    "lessonId": "les-...",
    "title": "向量加法练习",
    "items": [
      {
        "id": "vec-add-number-01",
        "kind": "number",
        "prompt": "向量 (3, 0) 加 (0, 4) 的模长是多少？",
        "answer": 5,
        "hints": ["先写出合向量。", "计算平方和。"],
        "explanation": "合向量是 (3, 4)，模长为 5。",
        "conceptIds": ["vector-addition"]
      },
      {
        "id": "vec-add-work-01",
        "kind": "work",
        "prompt": "画出首尾相接过程并说明合向量。",
        "rubric": ["画出两个向量", "首尾相接", "标注合向量"],
        "conceptIds": ["vector-addition"]
      }
    ]
  }
}
```

练习接口会向界面隐藏答案、解析和评分规则。每个概念题都应带 `conceptIds`，这样自评和复核都能更新掌握度与错题本。错误作答会进入错题本。次日再次答对会解除该错题。`teacher.mistakes_list` 返回 `dueAt`，到期项用 `teacher.session_start` 从对应 `checkId` 开始复习。

待复核练习用 `teacher.practice_attempt_list {"needsReview":true}` 查询，再用 `teacher.practice_review` 处理：

```json
{
  "attemptId": "pra-...",
  "correct": true,
  "feedback": "过程完整，首尾相接的图画对了。"
}
```

闪卡用 `teacher.flashcard_create` 创建。每张卡包含 `courseId`、可选的 `lessonId`、`front`、`back`、`conceptIds` 和 `tags`。到期卡用 `teacher.flashcard_list {"dueOnly":true}` 查询。用户评分后调用 `teacher.flashcard_review`，`rating` 为 0 到 3，分别表示再来、较难、记得和简单。

## 学员画像与学习计划

画像通过 `teacher.profile_update` 保存。根据对话中的明确信息更新称呼、目标、偏好、优势和待加强项，不根据一次答错就固化负面判断。

`teacher.plan_get` 会根据课程截止日期、每周学习时间、学习日、未完成讲次、错题和到期闪卡生成日程。界面展示该计划。需要解释时读取计划的 `date`、`items`、`minutes`、`due` 和课程信息，不要另编一套与数据库不一致的日程。

## 回答与验收

操作完成后：

1. 调用相关读取方法确认课程、讲次、练习、闪卡或请求状态已经持久化。
2. 调用 `teacher.request_update` 把已经完成的界面请求标记为 `completed`。
3. 告诉用户在哪里继续，例如“进入我的课程，打开《线性代数：看见向量空间》第一讲”或“到练习与复习页开始本轮 5 张闪卡”。
4. 说明使用了哪些材料、是否存在待复核答案，以及当前 Agent 是否完成了联网检索。
5. 不把保存成功描述成课堂已经自动播放，也不把待复核练习当作已评分。

## 工具字段约束

- 所有 ID 最多 120 个字符。课程、练习和讲次的批量写入都支持 `idempotencyKey`，同一键必须对应同一请求体。
- 讲次最多 200 步。每一步必须有 `id`、`say` 和 `ops` 数组。白板 ops 支持 `title`、`h`、`p`、`note`、`math`、`list`、`table`、`code`、`mark`、`col`、`page`、`svg`（经白名单过滤的几何示意图）、`chart`（由数据精确绘制的折线/柱状/散点/面积/饼图）、`plot`（由安全公式解析逐点计算的函数图像，可带 `params` 滑块、`points`、`lines`、`shade`、`tangents`）和 `anim`（沙箱内的 HTML 动画）。兼容 DSH 的 `t` 字段写法；空 `math` 节点会被降级忽略。
- 课程大纲条目的 `kind` 支持 `lesson`、`remedial`、`review`、`challenge`。`depth` 支持 `intuition`、`definition`、`derivation`、`application`、`extension`。
- 练习支持 `choice`、`blank`、`number`、`short`、`work`。选择题答案可写选项文本、从 0 开始的索引或字母。数字题支持 `tolerance` 与单位。
- 闪卡批量最多 120 张。
- 所有课堂答案都保留置信度与提示次数。收到低置信度、猜答或多次提示时，优先安排概念重讲和短练。

## 0.5.0 真实生成、旁支、资料与模拟卷工具

除上面的手动创建流程外，以下方法直接由插件服务完成模型调用与持久化，Agent 应优先复用它们，避免只看 UI 队列而漏掉用户已经在界面完成的学习记录：

- **定制课程**：`teacher.craft_start {"goal":"…","mode":"course"}` 生成访谈题；`teacher.craft_blueprint {"courseId":"…","answers":{…}}` 生成可编辑蓝图；`teacher.blueprint_revise {"courseId":"…","instruction":"…"}` 给出修改提案，`teacher.blueprint_apply` 应用。模型调用走 Node 本地 `agent.chat`，长度和推理由当前 profile 控制；系统课先 `teacher.craft_skeleton` 建骨架，再逐次 `teacher.craft_expand` 展开单元，所有长任务用 `teacher.job_get` / `job_list` / `job_cancel` / `job_resume` 跟踪、取消和恢复。
- **按讲生成课堂**：`teacher.lesson_generate {"lessonId":"…","courseId":"…","outlineLessonId":"…"}` 从课程大纲生成并保存带板书、公式与随堂检查的讲次；`teacher.session_start` 打开课堂。
- **课堂旁支**：`teacher.lesson_aside {"lessonId":"…","sessionId":"…","anchorStepId":"…","kind":"question|reexplain|correction","text":"…"}` 生成并持久化旁支步骤，`teacher.aside_list` 读取；`strategy`（`analogy|visual|example|simpler|deeper`）用于“换个讲法”。
- **即时答疑**：`teacher.assist_generate {"query":"…","mode":"explain|solve|visualize"}` 生成可播放白板答疑并保存对话。
- **资料与学习工具**：`teacher.material_upload` / `material_get` / `material_delete` / `material_digest` 管理资料库；`teacher.studio_generate {"kind":"sheet|cards|notes|quiz","courseId":"…"}` 生成并保存速查表、闪卡、笔记、测验；`teacher.short_generate {"topic":"…"}` 生成讲解短片。
- **设置与计划**：`teacher.settings_get` / `settings_update`；`teacher.plan_get` / `plan_save` / `plan_add_exam` / `plan_remove_exam` / `plan_toggle_item` / `exam_notes`。
- **备考与模拟卷**：`teacher.paper_create {"examId":"…","count":8,"minutes":45}` 按确认课程的蓝图分轮生成模拟卷（每轮 2 题，控制单次模型输出）；`paper_list`、`paper_start`、`paper_get`、`paper_answer`、`paper_finish`、`paper_delete`。交卷后返回逐题得分、正确答案、评分要点与解析；简答/过程题保留待老师复核。
- **项目**：`teacher.project_get {"courseId":"…","projectId":"…"}` 读取项目、里程碑、评分标准与提交；`teacher.project_submit` 保存项目说明并记录评分标准条目等待复核。
- **插件自有对话**：`teacher.chat_list` / `chat_send` / `chat_clear` 读写同一数据库。`chat_send` 流式返回 `delta` 事件，页面取消时保存已生成的部分回复。

界面里“开始”“交给老师”“举手提问”“换个讲法”“订正”等交互会先尝试直接调用上述结构化生成方法（`teacher.craft_start`、`teacher.lesson_aside`、`teacher.assist_generate` 等），同时保留 `teacher.request_create` 队列供 Agent 读取。Agent 在处理 `pending` 请求前，应先看对应课程/讲次是否已经由这些方法生成并保存，避免重复生成。

## 0.6.0 考试系统、工作目录与 `agent.run`

考试系统是独立于模拟卷的模块，数据在 `exam_assessments` 和 `exam_attempts` 两张表（schema 12）。界面入口是左侧导航「考试系统」，方法为 `teacher.assessment_*`，DSH 网关端点为 `assessment/list`、`get`、`create`、`update`、`delete`、`generate`、`start`、`answer`、`submit`、`regrade`、`reset`。

### 运行方式与边界

- 出题与判卷由插件服务主动调用 Node 本地 `agent.run` 完成，而不是等用户在对话里说一句话。`agent.run` 每次在 Node 的隔离临时 workspace 中运行，插件不能指定该临时目录，也不能直接读写它。
- 插件把每场考试的附件和抽取文本放在自己的持久工作目录 `<插件数据目录>/exams/<examId>/work/`。工作目录包含原始上传件（如 `讲义.pdf`、`练习题.docx`）、`<文件名>.txt` 抽取文本、`manifest.md`（文件清单）、`course.md`（关联课程的大纲与目标）、`exam.md`（标题、时长、说明），判卷时另写 `questions.json`、`answers.json`、`grading.md`。
- 模型只能通过 manifest `agent.tools` 声明的插件回调工具访问该目录。每次 `agent.run` 的提示词会说明当前 `examId`、工作目录与本次任务。
- 系统提示词在插件侧（`assessment_agent.go`）给出，并随 `agent.run` 的 `system` 字段发送；Node 会把本文件（`agent.md`）、`system` 与 `messages` 里的 system 内容一起作为开发者指令，把 user 消息作为任务提示。**不要在 `agent.md` 中硬编码某场考试的 ID。**
- 运行时只给模型一个动态工具 `call_v2_plugin`。调用格式固定为 `call_v2_plugin({"method":"teacher.exam_workdir_list","params":{"examId":"asm-..."}})`，`method` 必须是 manifest `agent.tools` 中列出的精确方法名。

### 出题回调工具

`teacher.assessment_generate {"examId":"…"}` 会启动 `exam_generate` 任务并优先调用 `agent.run`。**有上传资料时不存在 `count` / `focus` 参数**，即使调用方传入也会被忽略；只有没有上传资料、按课程或说明出题时才使用 `count`（默认 10）与 `focus`。流程如下：

1. `teacher.exam_workdir_list {"examId":"…"}`：列出工作目录文件名、大小和是否为文本。
2. `teacher.exam_workdir_read {"examId":"…","path":"manifest.md"}`：读取清单、课程大纲、考试说明或任一 `.txt`/PDF/DOCX 抽取文本。`path` 只能是工作目录内的相对路径，`../`、绝对路径和符号链接会被拒绝。
3. 有上传资料时按资料整理全部原题（规则见 0.6.1 节）；没有资料时依据课程大纲、考试标题/说明与 `count` / `focus` 出题，不虚构教材页码。默认支持 `choice`、`multi`、`blank`、`number`、`short`、`work`、`order`。
4. `teacher.exam_submit_items {"examId":"…","items":[…],"source":"course|document|agent","feedback":"…"}`：保存题目并重算总分、把状态置为 `ready`。该工具会校验题型、选项数、答案（choice/multi/order 必须有有效答案）并把分值限制在 0.01–1000。未调用它时，服务也会尝试解析模型最终回复里的 `{"items":[…]}` 作为兜底；两者都没有则任务失败且保留原有题目。

题目对象字段：

- `kind`、`prompt`（switch：Markdown；公式用 `$...$`/`$$...$$`；表格用 Markdown 表格语法）、`points`、`explanation`、`difficulty`（1–5）。
- `options`（choice/multi/order 至少两项字符串）、`answer`（choice 为字母或选项文本，multi/order 为字母数组；blank 为可接受答案数组；number 为数值；short/work 为参考答案文本）、`tolerance`、`unit`。
- `rubric`（简答/过程题的评分要点数组）、`source`/`page`（资料出处）、`media`（图片链接/路径）、`svg`（经前端白名单过滤的内联 SVG）与 `plot`（函数图数据，前端用 plotSvg 生成 SVG）。
- 题目通过 `teacher.assessment_get` 交给学生时会移除 `answer`、`rubric`、`explanation`；只有交卷后才在报告里返回。

### 判卷回调工具

`teacher.assessment_submit`（或 `assessment_regrade`）会持久化交卷时间并把作答保存为 `grading`，再启动 `exam_grade` 任务调用 `agent.run`：

1. 服务把 `questions.json`（含参考答案、评分要点、分值）、`answers.json`（考生答案）和 `grading.md` 写入该次考试工作目录；`teacher.exam_grading_context {"examId":"…"}` 可直接返回考试、题目、参考答案与最新一次作答。
2. 判卷智能体逐题评分，并可回读工作目录中的原始资料核对。
3. `teacher.exam_submit_grades {"examId":"…","attemptId":"att-…","grades":[{"itemId":"q-1","points":4,"feedback":"…","reference":"…","keyPoints":["…"],"needsReview":false}],"feedback":"总评"}`：服务校验 `itemId` 存在，把 `points` 夹在 0 到该题满分之间；同一 `itemId` 重复出现时后一条覆盖前一条，总分按最终逐题分数汇总，写入 `gradedAt`、`gradedBy:"agent"`；漏评的题记 0 分并标 `needsReview:true`，保证总分覆盖全卷。未调用工具时，服务尝试解析最终回复中的 `{"grades":[…],"feedback":"…"}`。
4. 客观题依据参考答案（单选/多选/排序/填空/数值及 tolerance），简答/过程题依据 rubric 给部分分；反馈使用中文，指出正确点、失分原因与改进方式。
5. **模型不可用时保留客观题结果**：若 `agent.run` 调用失败或没有返回任何可解析的成绩，服务不会伪装成完整判卷完成，而是把尝试标为 `grading_failed`，保留作答，用确定性规则给出客观题（单选/多选/排序/填空/数值）分数与 `gradedBy:"auto"`，每道主观题记 0 分并标 `needsReview:true`，总分只汇总已确定的客观题得分且不会判定及格。任务返回失败并带明确错误信息；页面显示“智能体判卷未完成”及“重新判卷”按钮，用户可再次调用 `assessment_regrade` 或 `assessment_submit` 重试，重试会清除旧的降级分数后重新调用 `agent.run`。

### 时间与持久化

- 考试配置有 `durationMinutes`（1–600，默认 60）、可选 `startAt`/`deadlineAt`（ISO 8601 或浏览器本地时间）和 `passScore`。`deadlineAt` 必须晚于 `startAt`。
- `teacher.assessment_start` 创建或恢复唯一 attempt，实际截止时间为 `min(startedAt + durationMinutes, exam.deadlineAt)`，并写入数据库。前端倒计时取该时间，归零自动提交；刷新页面会恢复剩余时间、答案与判卷状态。
- 在截止时间之后到达的保存答案或开始请求会被视为超时并自动交卷并启动判卷任务。已开始或已出分（含 `grading_failed`）的试卷不可再改题、重新生成或覆写题目，可 `assessment_reset` 后重考；判卷任务运行中不能重置。
- 生成与判卷任务分别以 `exam_generate`、`exam_grade` 记录在 `craft_jobs`，支持 `job_get` / `job_cancel` / `job_resume`；页面重新打开时若尝试处于 `grading`，会重新挂到同一个判卷任务，不会重复调用模型。

### 上传

- 前端使用 `upload/begin` 的分块上传，传入 `mode:"assessment"` 与 `materialId:"<examId>"`。服务把原始文件写入工作目录，按类型抽取文本：PDF 使用现有 PDF 文本层解析（扫描件无文字层时明确警告，不做 OCR），DOCX 读取 `word/document.xml`，纯文本直接保存；旧版二进制 `.doc` 无法解析，会提示另存为 `.docx` 或 PDF。单文件上限 200 MB，与资料库一致。
- 判卷报告不会把考生本地的 `media.path` 返回给浏览器，只保留可展示的 `media.url/alt/caption`；`teacher.exam_workdir_read` 拒绝绝对路径、`..`、目录以及路径链上的符号链接。

## 0.6.1 考试系统更新：上传资料按全部原题整理与内置单轮回退（Issue #49）

本节是对 0.6.0 考试系统章节的补充，冲突时以本节和 `internal/service/assessment_fallback.go` 的 system prompt 为准。

### 上传资料模式：题量由资料决定

- 只要考试已上传至少一份资料，`assessment_generate` 就是「上传资料模式」：不存在“出题数量”参数，`count`、`focus`、`kinds`、`difficulty`、`options` 在前端、Go 服务与 DSH 网关三层都会被忽略，避免旧客户端或直接 API 调用截断、筛选或改写原卷。
- 上传试卷、练习卷或题库时，题量必须等于资料中的原题总数：不新增题、不删题、不合并、不拆分、不省略任何大题或小题，不因题量多、篇幅长而截断。题目顺序、题型、选项内容与原题分值保持原样；资料给出每题分值时写入 `points`，未给分值时才用合理默认值。
- 教师版、参考答案、解析或评分标准（如“教师版”“答案”）按题号把对应内容写入 `answer`、`explanation`、`rubric`，答案页本身不算考题。
- 上传的只是讲义或教材时，按覆盖的知识点整理可考题目，题量由内容决定，同样不设固定数量、不截断。
- 原文中的表格、公式、坐标、几何图形分别用 Markdown 表格、LaTeX（`$...$` / `$$...$$`）、`svg` 或 `plot` 还原；文字层无法确认的图形或公式尽力还原，确实无法还原时在 `feedback` 中如实说明，不静默丢弃题目。
- 没有上传资料时才回到课程出题：使用调用方给出的 `count`（默认 10，上限 120）与 `focus`，提示词中保留「出 N 道题」「重点范围：…」。
- 上传资料模式不使用 120 题的课程出题上限：`teacher.exam_submit_items`、最终 JSON 解析与 `assessment_update` 在 `files` 非空时都不限制题数，原卷有多少题就保存多少题；只有手动出题与课程出题保留 120 题上限。

### 运行路径：`agent.run` 优先，无 Agent grant 时回退一轮 `agent.chat`

- 出题与判卷仍以 `agent.run` + `agent.tools` 回调为主路径（`teacher.exam_workdir_list`、`exam_workdir_read`、`exam_submit_items` / `exam_grading_context` / `exam_submit_grades`）。
- 桌面插件应用以用户身份调用，没有绑定 Agent grant，宿主会在调用模型前直接拒绝 `agent.run`：`plugin agent run requires an Agent grant and plugin gateway`。服务识别这类“Agent grant / plugin gateway / runtime 未配置”错误后，自动改用一轮无工具的 `agent.chat`；取消、超时与上游模型错误不会触发回退，仍按原逻辑失败。
- 回退模式使用的 system prompt 明确写明：当前是无工具单轮模式，没有向模型提供任何工具，忽略 `agent.md` 中关于 `call_v2_plugin`、`teacher.exam_*` 的调用说明，不要调用工具、不要假装调用工具、不要要求先读取工作目录，用户消息已包含全部资料与规则，只输出合法 JSON。
- 无工具回退时，服务把工作目录中每份上传资料的抽取文本（缺失时从保留的原件重新抽取）按顺序拼进用户提示词，带文件名、页数与警告；没有上传资料时拼入 `course.md` 与 `exam.md`。资料文本合计超过 1 MiB 的无工具上下文上限时显式报错并保留原有题目，不静默截断。
- 出题回退要求模型只返回 `{"items":[...],"feedback":"..."}`；判卷回退把全部题目、参考答案、`rubric`/`explanation`、考生答案以及客观题确定性预判 `objectiveSuggestions` 以 JSON 嵌入提示词，要求每题恰好一条 grade，只返回 `{"grades":[...],"feedback":"总评"}`。两者都复用与工具路径相同的 `normalizeAssessmentItems` / 分数夹紧 / 去重汇总 / 持久化逻辑。
- 回退调用失败或返回内容无法解析时：出题任务失败并保留原有题目；判卷任务按 0.6.0 的降级规则保留作答与客观题预判分（`gradedBy:"auto"`、主观题 `needsReview:true`、`status:"grading_failed"`），可用 `assessment_regrade` 重试。
- 解析容错：单轮模型常把题型写成 `type:"选择题"`、`single_choice`、`fill_blank`、`calculation`、`作图与综合题`、`综合探究题` 等标签、把 `rubric` 写成一段字符串、省略 `id`，或在选项前带 `A.`。解析层接受 `kind/type/category/questionType` 的英文别名与中文题型：先做已知标签精确映射，未知标签再按中文关键词归并（多选→multi、判断/选择→choice、填空→blank、排序→order、简答→short、作图/综合/探究/实验/解答/计算/证明/应用等→work）；仍无法判断时，有 ≥2 个选项按选项归为 choice/multi，有题干无选项归为 work。`rubric` 可为字符串或数组并会按行拆成评分要点，选项前缀会剥离（前端已自绘字母徽标），缺省 `id/number` 按顺序补齐；`points` 也接受 `"3分"` 这类字符串。目标是资料里的每一道题都不因模型自创的标签而整卷失败。
- 页面错误提示：`failed` 类错误直接展示后端真实原因（例如资料超过上下文上限、模型调用失败、JSON 无法解析），不再统一显示「出了点问题，请稍后再试。」。

### 前端展示

- 设置页上传至少一份资料后：不再渲染「出题数量」与「重点范围」输入框；标题变为「按上传资料整理全部考题」，展示“已上传 N 份资料 · 将按资料中的全部原题整理”，按钮为「整理全部题目」，进行中显示「智能体正在逐题整理全部资料…」。请求体只发送 `{"examId": …}`。
- 未上传任何资料时：保持「出题数量 + 重点范围 + 生成考题」的原有界面与请求。
## 0.6.2 PDF 版面还原、原卷图形与真实模型兼容（Issue #50）

本节是对 0.6.0/0.6.1 考试系统的修正，冲突时以本节和 `internal/service/assessment_agent.go`、`internal/service/assessment_fallback.go` 的 system prompt 为准。

### 背景：为什么不再用 Go 文本抽取给模型读 PDF

- 旧版 `internal/service/pdf_extract.go` 用通用库抽 PDF 文本，会丢掉大量数学排版的公式字形：整式乘除的上下标、分式、∠/△/≌/∥/⊥/° 等 Symbol 字体字符，以及原卷里的几何图（嵌入位图）。真实 29 页初二期中数学教师版 PDF 上，模型只拿到残缺文本，于是出现了「原卷四个选项均为图片公式，无法还原」这类占位选项和坐标写错。
- 运行环境核实：桌面插件应用的 `agent.run` 线程只有动态工具 `call_v2_plugin`，没有文件读取、shell 或看图能力，工具返回值只能是文本。因此「把 PDF 丢进目录让 agent.run 自己看图」在当前宿主不可行；插件改用浏览器里的 **pdf.js** 做版面还原，把还原后的正文和原卷图裁剪件写入考试工作目录，智能体读取的是这份还原结果，原件 PDF 一直保留在工作目录里。

### 页面端（浏览器，pdf.js 4.10.38，全部资源在插件 `ui/pdfjs/` 内，无外网）

- `frontend/src/core/pdf-layout.js`：`transcribePdfPage(items, {page, figures})` 把 pdf.js `getTextContent({disableNormalization:true})` 返回的逐字形片段（含坐标、宽高）还原为按页按行的正文：
  - 按纵向区间把不同数学字体的片段聚成一行；忽略着重号（全角句点）与印刷页脚「第 N 页/共 N 页」；
  - 行顶部上方的通栏水印/广告（如培训机构横幅、二维码提示）整行丢弃；
  - 小字号且相对基线抬高的片段写成 `x^{2}`，降低的写成 `S_{1}`；多字符数学块（如 `"x y"`、`"a b"`、`"ab"`）里的脚本按横向位置拆开挂到它前面的字母：`x y`+上标 3 → `x^{3}y`，`a b`+上标 2 → `a^{2}b`；
  - 同一位置上下叠放的分子/分母（算子后的上标与下标）写成 `\frac{1}{2}`；相邻同角色片段合并为一个指数；`S` 后的 Δ + 字母并入下标（`S_{\triangle ABC}`）；
  - Symbol 字体的私有区码位（U+F0xx）映射回数学符号：∠ × ÷ ⋅ ° ± ≤ ≥ ≠ ∴ Δ → 等（`PDF_SYMBOL_MAP`）；多片大字括号（F0E6–E8、F0EC–EF、F0F6–F8）丢弃；仍未知的字形输出 `□`，并在提示词中告知模型这是不可读字形。
  - 原卷嵌入位图（`getOperatorList()` 的 `paintImageXObject` 等算子经 CTM 变换得到 PDF 用户坐标包围盒）过滤掉 8pt 以下的小点与右上角二维码/机构印章，按阅读顺序在正文对应位置插入 `[原卷图 assets/fig-pN-M.jpg]`。
- `frontend/src/ui/exam-pdf.js`：上传后（或打开旧考试发现 PDF 没有 `layout` 字段时）自动在页面里用 pdf.js 解析：`assessment/file-part` 分段取 PDF 原件（新上传直接用浏览器里的 File 字节）→ 逐页转写 → 把每个图形用同一页面渲染到 2x canvas 后按包围盒裁成 JPEG（≤380KB/张）→ `assessment/save-asset` 写入 `<workdir>/assets/` → `assessment/save-layout` 写入 `<stored>.layout.md`。
- 还原过程中页面显示「正在用 pdf.js 还原 PDF 版面…第 N / M 页」与裁剪进度；还原完成前「整理全部题目」按钮禁用，失败时显示明确原因并阻止用残缺资料出题。文件行显示「已还原版面」。

### 服务端（Go）

- `exam.AssessmentFile` 新增 `layout` 字段（工作目录里的 `.layout.md` 文件名）。PDF 上传后 `extracted` 为空、`warning` 说明「将在页面用 pdf.js 还原版面」；不再把 Go 抽取文本当作 PDF 的题目正文（TXT/Markdown/DOCX 仍走 `extracted` 的 `.txt`）。
- 新增 DSH 端点（`internal/service/assessment_layout.go`，在 `dsh_dispatch.go`/`dsh_assessments.go` 注册）：
  - `assessment/file-part {examId, stored, from, to}`：按区间返回 PDF 原件 base64（每段 ≤3MiB，沿用 `originalPartDefault/originalPartMax` 常量），`stored` 必须是本次考试上传的 PDF；
  - `assessment/save-layout {examId, stored, text}`：写 `<stored>.layout.md`（≤4MiB），把文件的 `layout` 设为该文件名、清空 `extracted`/`warning`，重写 `manifest.md`；考试已开始或已交卷时拒绝；
  - `assessment/save-asset {examId, name, base64}`：单张 JPEG/PNG ≤512KB，文件名必须匹配 `^[A-Za-z0-9][A-Za-z0-9._-]{0,80}\.(jpg|jpeg|png|webp)$`，写入 `<workdir>/assets/`，拒绝 `../`、子目录、符号链接和其他扩展名；
  - `assessment/asset {examId, name}`：返回该原卷图形的 base64 与 mime，供页面 `<img>` 显示（考试中、报告、出题预览都用它），同样做文件名与符号链接校验。
- `teacher.exam_workdir_read` 读取 `.pdf` 时改为返回 `<stored>.layout.md`（带 `layout:true`），没有还原结果时返回明确错误「这份 PDF 还没有版面还原结果…」，不再返回旧 Go 抽取文本；`.txt`/`.md` 等照旧。
- `manifest.md` 额外写出每份文件的 layout/旧抽取说明与「读取约定」：`x^{2}`、`S_{1}`、`\frac{1}{2}` 的含义，`[原卷图 assets/…]` 对应 `media` 的写法，表格与公式要求。
- 题目写入时 `bindAssessmentItemAssets` 校验 `media`：只保留 `path`（或 `url`）指向本次考试某份 layout 中出现过的 `[原卷图 assets/…]`、且文件真实存在于 `assets/` 的项，重写为 `path:"assets/fig-pN-M.jpg"`；绝对路径、URL scheme、`../`、未在本卷 layout 出现过的图、不存在的文件全部丢弃。`teacher.exam_submit_items` 与「模型只返回 JSON」两条路径都调用它。
- `sanitizeAssessmentForStudent`、`assessmentReport`、`dshAssessmentResultsView` 完整保留并映射 `media.path`（0.6.0/0.6.1 在报告映射时丢了 `path`，导致考试页与成绩页看不到图）。

### 提示词（system prompt 与任务提示，均随代码维护）

- `assessmentGenerateSystemPrompt`（agent.run 主路径）与 `assessmentGenerateDocumentRules` 明确：先读 manifest.md，PDF 读 `*.layout.md`（全部页含末尾答案页），不把 `.pdf` 原件或旧抽取文本当题目正文；layout 记号转规范 LaTeX（`x^{2}`→`$x^2$`、`S_{1}`→`$S_1$`、`\frac{1}{2}`→`$\frac{1}{2}$`）；每个 `[原卷图 assets/fig-pN-M.jpg]` 写进对应题的 `media:[{"path":"assets/fig-pN-M.jpg","alt":"…"}]`，不要用 SVG 重画原卷已有图；`□` 用上下文/答案页还原；**禁止**「原卷公式为图片，无法还原」「原卷选项均为图片，文字无法抽取」「此处省略公式」「（略）」等占位，每个题干和每个选项必须完整；表格转 Markdown 表格；答案页不算考题；简答/过程题 `answer` 写完整参考解答、`rubric` 给 2–5 条可给分步骤要点、`explanation` 写实际推理（不得只写「证明见解析」「略」）；原卷条件逐字照抄，不自行添加原文没有的绝对值/括号，疑点写进 feedback。
- `assessmentGenerateChatSystemPrompt`（agent.chat 无工具回退）补充同样的字段约定：`media` 数组、`rubric` 字符串数组、版面记号转 LaTeX、禁止占位。
- `assessmentMaterialBundle`（回退的上下文打包）优先读 `file.layout`（找不到 layout 的 PDF 直接报错要求先在页面完成还原，不再用 Go 抽取顶替），把 layout 全文按原样嵌入，并在每份资料标题后说明正文来自版面还原、图形标签需写进 media。资料合计超过 1 MiB 仍显式报错不截断。
- 真实判卷字段兼容：真实判卷模型返回 `{"itemId":"q-1","score":3,"comment":"选C，正确。"}`（score/comment）而非任务要求的 `points/feedback`。原先直接反序列化到 `exam.AssessmentGrade`，导致所有分数静默变成 0、评语为空，而总评仍写着 "总分106/120"——一份全对的卷子被记成 0 分。现在 `decodeGradesFlexibly`（`assessments.go`）同时服务「模型只返回 JSON」与 `teacher.exam_submit_grades` 回调两条路径：键名大小写不敏感，得分接受 `points/point/score/marks/grade/value` 及 `"3分"`、`"2/3"`、`{"score":3}` 等写法，评语接受 `feedback/comment/reason/remark/note/explanation`，`itemId` 接受 `q-3/3/"第3题"/数字`；缺评语但有得分时补默认中文评语；支持 `summary` 作为总评、`results` 作为成绩列表别名。真实返回样本固化为 `testdata/real_grade_score_comment.json`，回归测试 `grade_compat_test.go` 校验 29 题逐题得分与评语均保留、逐题之和 106 = 总评 106/120。判卷 system prompt 与回退提示同时明确要求写 `points/feedback` 并保持总分等于逐题之和。
- 开始考试的路由修复：`Setup.startExam()` 原先只调用 `navigate('assessment', { examId })`，但 `App.jsx` 以 `route.screen + JSON.stringify(route.params)` 作为页面 key，参数没变导致不会重新挂载，`useLoad` 缓存仍是开考前的 `attempt` 为空，点击「开始考试」后一直停在设置页（真实 E2E 在等待倒计时时超时发现）。现在带上 `started: Date.now()` 触发重载，倒计时、29 道题、公式与原卷图立即出现。
- 真实模型兼容：`decodeAssessmentItemsFlexibly` 新增 `media`（别名 `images/figures/figuresList`，对象取 `path/url/file/src` 与 `alt/caption`）解析；`flexibleOptionTexts`/`optionObjectText` 支持真实模型常见的选项对象 `{"label":"A","text":"实"}`、`{"key":"D","value":"$x^2$"}`、`{"C":"中"}` 及混合数组，并在带 label 时剥掉正文里重复的 `A.`/`B．` 前缀；选择题的 `answer` 仍按 label/文本匹配回字母。
- 判卷沿用 0.6.0/0.6.1 的 `exam_grading_context` / `exam_submit_grades` 与单轮回退；题干、参考答案与 rubric 的质量直接决定得分合理性。

### 页面展示与验收

- Setup 预览、Sitting 考试中、Report 成绩报告三处都渲染 `item.media`：`ExamMedia` 通过 `assessment/asset` 取图并显示为 `<img>`（带缓存、加载中/失败提示、alt/caption）。选项和题干里的 `$...$`/`$$...$$` LaTeX 由 KaTeX 渲染，Markdown 表格由 `RichText` 渲染。
- 实测（29 页《2023 北京北师大实验中学初二（上）期中数学（教师版）》）：页面 36 秒左右完成 29 页转写并裁出 36 张原卷图（4KB–30KB/张）；真实智能体返回 29 题/120 分；第 6 题四个选项均为完整 LaTeX 公式；第 2 题恢复 `(5,-3)` 关于 y 轴对称选 A；第 7 题 D 选项 `$AD=\frac{1}{2}BC$`；21 题 `x^{3}y`、27 题 `4a^{3}b+6a^{2}b^{2}`；18 道带图题的 19 张原卷图全部通过 `media.path` 显示；题干/选项无占位文字；预览页 0 个 KaTeX 错误。
- 相关内容：`internal/service/assessment_layout_test.go`、`real_model_v3_test.go`（真实模型返回对象选项的回归样本 `testdata/real_model_29_v3.json`）。

