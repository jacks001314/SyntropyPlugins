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
