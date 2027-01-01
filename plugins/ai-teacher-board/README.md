# AI 教师黑板 0.6.2

AI 教师黑板是一款独立长期运行的 V2 插件应用。它把结构化教学内容变成可播放的板书课堂，并持久保存课程蓝图、检查答案、概念掌握度、错题、练习、闪卡、学习计划与学员画像。当前版本对齐 [dsh-aha-tutor](https://github.com/BaronCyrus/dsh-aha-tutor) 的核心学习路径。

V0.3.0 起，插件拥有自己的 HTML 应用页面、自己的对话区、自己的 SQLite 数据库与自己的消息处理。它不再注入宿主 ShadowRoot，不再导出 `mount(context)`，也不再向某个任务绑定的 Agent 派发消息。


## 0.6.2 PDF 版面还原、原卷图形与真实模型选项兼容（Issue #50）

0.6.1 虽然把题量改成了"按上传资料全部整理"，但给模型的 PDF 正文仍来自旧 Go 文本抽取，公式字形（上下标、分式、∠/△/≌ 等符号）和几何图大量缺失。真实 29 页初二期中数学教师版 PDF 实测时，模型只能看到残缺文本，于是第 6 题四个选项全部输出「原卷公式为图片，无法还原」，第 2 题坐标写错，几何题没有图。0.6.2 修复根因并逐题对照原卷验证。

- **页面端 pdf.js 版面还原（替代旧文本抽取）**：上传 PDF 后在考试页面用内置的 pdf.js 4.10.38（`ui/pdfjs/`，离线，无外网）逐页 `getTextContent({disableNormalization:true})`，按字形坐标重建行、上下标（`x^{2}`、`S_{1}`、`x^{3}y`、`a^{2}b` 等）、竖排分数（`\frac{1}{2}`）与 Symbol 字体私有区数学符号（∠ × ÷ ⋅ ° ± ≤ ≥ ≠ ∴ Δ →），过滤页眉水印与页脚，写出 `<pdf>.layout.md` 到考试工作目录。新文件 `frontend/src/core/pdf-layout.js` 与 `frontend/src/ui/exam-pdf.js`。
- **原卷图形裁剪入库**：页面用 `getOperatorList()` + CTM 求出 PDF 页面中每张嵌入位图的包围盒，过滤小点与二维码，把页面渲染成 2x canvas 后按包围盒裁成 JPEG 写入 `<workdir>/assets/fig-pN-M.jpg`，并在 layout 对应位置插入 `[原卷图 assets/fig-pN-M.jpg]`。真实试卷 29 页裁出 36 张图（4–30KB/张），转写+裁剪在页面上约 36 秒完成，显示进度并阻止在还原完成前出题。
- **服务端新端点与字段**：`exam.AssessmentFile.layout` 记录还原稿；新增 `assessment/file-part`（分段读原件）、`assessment/save-layout`、`assessment/save-asset`、`assessment/asset`（返回图形 base64 供 `<img>`），均有文件名/大小/路径穿越/符号链接校验；`teacher.exam_workdir_read` 读 `.pdf` 时返回还原稿，没有还原稿时给出明确错误，不再悄悄用旧抽取。`manifest.md` 写明 layout 记号读法与 `media` 约定。实现见 `internal/service/assessment_layout.go`。
- **提示词**：`assessment_agent.go` 的出题 system prompt / 文档规则与 `assessment_fallback.go` 的无工具回退 system prompt、用户消息均明确：PDF 读 `*.layout.md`；记号转规范 LaTeX；原卷图写进 `media:[{"path":"assets/fig-pN-M.jpg","alt":"…"}]` 而不是重画 SVG；`□` 用上下文/答案页还原；禁止「无法还原」「文字无法抽取」「（略）」类占位；每个题干与选项必须完整；解答题 `answer` 写完整参考解答、`rubric` 给多条可给分步骤、`explanation` 写实际推理；原卷条件逐字照抄。模型只返回 JSON（不走工具回调）的路径同样校验并绑定 `media`。
- **原卷图全程可见**：修复 0.6.0/0.6.1 报告映射丢失 `media.path` 的问题；Setup 预览、Sitting 考试中、Report 成绩报告都通过 `assessment/asset` 渲染原卷图（`ExamMedia`/`ItemMedia`）。`media.path` 只保留本次考试 layout 中真实出现且已存盘的 `assets/` 文件，其余一律丢弃。
- **真实模型兼容**：真实模型把选项写成 `{"label":"A","text":"实"}`、`{"key":"D","value":"$...$"}` 或 `{"C":"中"}` 这类对象而非字符串数组，0.6.1 的解析直接报 `question 1 (choice) requires at least two options` 整卷失败。现在 `flexibleOptionTexts`/`optionObjectText` 兼容对象与混合数组并剥离重复的 `A.` 前缀，`decodeAssessmentItemsFlexibly` 解析 `media`。真实模型返回样本固化为 `internal/service/testdata/real_model_29_v3.json` 与回归测试 `real_model_v3_test.go`。
- **判卷字段兼容（真实判卷实测发现）**：判卷模型返回 `{"itemId":"q-1","score":3,"comment":"…"}`，服务端原先只认 `points/feedback`，29 题全部被记 0 分且评语为空，总评却写着 106/120。`decodeGradesFlexibly` 让 JSON 回退与 `exam_submit_grades` 回调都接受 score/comment 等别名、`"3分"`/`"2/3"` 字符串分数、数字/`第3题` 形式的 itemId，并在缺少评语时补默认评语；判卷提示词明确要求 points/feedback 且总分等于逐题之和。真实返回样本见 `testdata/real_grade_score_comment.json` 与 `grade_compat_test.go`。
- **交卷点击丢失修复（真实点击实测发现）**：在输入框中作答后第一次点击「交卷并交给智能体判卷」，blur 触发的「已自动保存」提示会插到最后一道题卡片下方，把 sticky 交卷栏在 mousedown 与 mouseup 之间下推约 30px，mouseup 落到页面背景上，点击没有传到按钮、也不会发出交卷请求。现在保存提示移到固定高度的答题头（`.aha-assessSittingMeta` / `.aha-assessSaved`），交卷按钮位置不再跳动。
- **开始考试路由修复**：`Setup.startExam` 只改 examId 不变路由 key，`AssessmentScreen` 不重挂载，点击「开始考试」后停设置页。现在路由参数带 `started` 时间戳触发重载。
- **参考答案与评分要点自动补全（真实出题实测发现）**：原卷答案页本身写着「作图略」「证明见解析」，模型会把占位照抄进 `answer`/`rubric`，虽然 `explanation` 已经写对，判卷和报告仍拿不到可给步骤分的参考答案。新增 `assessment_quality.go`（`inspectAssessmentPlaceholders`）检查占位文字、只有结论的参考答案、只有一句笼统描述的评分要点，`assessment_repair.go`（`repairAssessmentQuality` / `repairAndSaveAssessment`）用一次窄范围修订只改写这些简答/解答题的对应字段，工具回调与 JSON 回退两条路径都适用。修订只改 `answer`/`explanation`/`rubric`，题干、选项、分值、题号与其他题目逐字保留；修订调用失败时保留原卷并如实报告未补全项。回归测试见 `assessment_quality_test.go`、`assessment_repair_test.go`。
- **实测验收**：真实桌面插件安装（ft，0.6.2）中通过页面控件新建考试、上传这份 29 页 PDF、等待版面还原、点击「整理全部题目」：真实智能体返回 29 题/120 分，29 题全部入库；第 6 题四个选项均为完整 LaTeX 公式并可正常渲染；第 2 题恢复 `(5,-3)` 关于 `y` 轴对称选 A；第 7 题 D 选项 `$AD=\frac{1}{2}BC$`；第 21 题 `x^{3}y`、第 27 题 `4a^{3}b+6a^{2}b^{2}`；18 道带图题共 19 张原卷图通过 `media.path` 正常显示；题干/选项无占位；11 道解答题的参考答案与评分要点经自动补全后不再含「作图略」「证明见解析」，每题至少 2 条带分值的步骤要点；预览页 292 个 KaTeX 公式 0 错误、19/19 原卷图加载成功；点击「开始考试」进入倒计时答题页，用真实控件答完 29 题并点击「交卷并交给智能体判卷」（mousedown 到 mouseup 按钮位置不变），服务端创建 `exam_grade` 作业由真实智能体判卷：`gradedBy=agent`，29 题逐题得分与中文反馈，总分等于逐题之和，报告页显示成绩、29 条反馈、公式 0 错误与 19 张原卷图。`gofmt`、`go vet ./...`、`go test ./... -count=1`、`node tools/plugins.mjs verify`、`node tools/plugins.mjs build` 通过。

## 0.6.1 上传试卷按全部原题整理与桌面端可用性修复（Issue #49）

0.6.0 在桌面端、上传 29 页 PDF 试卷后仍显示出题数量，点「生成考题」只得到泛化错误「出了点问题，请稍后再试。」。本版本针对这条真实使用链路修复三处问题。

- **上传资料不再需要选择出题数量**：只要这场考试已上传任何资料（PDF、DOCX、TXT、Markdown 等），设置页就隐藏「出题数量」与「重点范围」，改为展示资料份数与提示「已上传 N 份资料 · 将按资料中的全部原题整理」，按钮为「整理全部题目」。前端请求只带 `examId`，旧客户端或直接 API 调用随附的 `count`、`focus`、`kinds`、`difficulty`、`options` 会在 Go 服务与 DSH 网关两层被忽略，因此不会截断或改写原卷。
- **按原卷逐题整理**：上传资料模式下，`agent.run` 提示词与内置单轮提示词都明确要求完整读取全部资料，题量等于资料中的原题总数，不新增、不删除、不合并、不拆分、不省略，保持原顺序、原题型、原选项、原分值与原答案。教师版或答案页里的参考答案、解析、评分标准按题号写入 `answer` / `explanation` / `rubric`，答案页本身不算题。没有上传资料的课程出题仍沿用「出题数量 + 重点范围」。
- **上传资料不设题量上限**：手动出题与课程出题保留 120 题上限；只要考试已有上传资料，整理、回写与写入接口都不再套用这个上限（测试覆盖 130 题原卷完整保留），避免「上传多少考多少」被截断。
- **桌面端 `agent.run` 不可用时自动回退 `agent.chat`**：桌面端以用户身份调用插件应用，没有绑定 Agent grant，宿主会直接拒绝 `agent.run`（`plugin agent run requires an Agent grant and plugin gateway`）。出题任务与判卷任务现在捕获这类错误后，改用一轮无工具的 `agent.chat`，把工作目录中的资料全文、题目、参考答案、评分标准与考生答案嵌入提示词，只要求模型返回 `items` / `grades` JSON，再走与工具路径相同的校验与持久化逻辑。资料文本合计超过 1 MiB 的无工具上下文上限时会明确报错，不会静默截断成一份残缺试卷。
- **兼容真实模型输出**：单轮回退时模型常以 `type:"选择题"`、`single_choice`、`fill_blank`、`calculation`、`作图与综合题`、`综合探究题` 等标签代替 `kind`、把 `rubric` 写成一段文字、省略 `id` 或在选项前带 `A.`。解析层先做已知中英文标签精确映射，未知标签再按中文关键词归并（多选→multi、选择/判断→choice、填空→blank、排序→order、简答→short、作图/综合/探究/实验/解答/计算/证明→work），仍无法判断时按选项数量或题干形状归为 choice/multi/work，保证模型自创标签不会让整卷失败。字符串 `rubric` 会转成评分要点数组，选项字母前缀会剥离，缺省 `id` 按顺序补全。两份真实 29 题输出已保存为测试夹具 `internal/service/testdata/real_model_29.json` 与 `real_model_29_v2.json`，解析结果均为 10 选择 + 8 填空 + 11 解答/探究。
- **错误信息如实展示**：`failed` 类错误不再被前端替换成泛化文案，页面直接显示后端给出的真实原因（例如资料超过上下文上限、模型调用失败、JSON 无法解析等），便于用户判断是重试还是调整资料。
- **验证**：新增 `assessment_fallback_test.go`，覆盖上传试卷忽略数量/范围并保留全部原题、课程出题仍按数量生成、无 grant 时出题与判卷回退 `agent.chat`、取消/超时/模型错误不误回退、回退失败仍保留作答与客观题预判分、超大资料显式失败。`gofmt`、`go vet ./...`、`go test ./... -count=1`、`node tools/plugins.mjs verify` 与 `node tools/plugins.mjs build` 全部通过。

## 0.5.5 桌面端修复：pdf.js 资源统一使用 .js 扩展名

0.5.4 在浏览器/Playwright（HTTP 静态服务）里渲染正常，但在 Windows 桌面客户端里点「看原页」会显示「原页没画出来」并退回文字视图。

- **根因**：Windows 上 Go 的 `mime.TypeByExtension(".mjs")` 返回 `text/plain`，桌面 `plugin-v2-app-broker` 的 `safeContentType()` 对 `.js`/`.mjs` 只接受 `text/javascript` 或 `application/javascript`，因此 `pdf.min.mjs`、`pdf.worker.min.mjs` 与 168 个 CMap `.bcmap.mjs` 全部被拒（502「插件应用资源无效」），动态 `import()` 失败。`.js` 在 Windows 上映射为 `application/javascript`，可被接受。
- **修复**：把 `frontend/public/pdfjs/` 与构建产物 `ui/pdfjs/` 下全部 170 个 pdf.js 文件由 `.mjs` 改为 `.js`（内容不变，仍是 ES module），`book.js` 的 `pdf.min.js`、`pdf.worker.min.js`、`cmaps/<name>.bcmap.js` 引用同步更新。
- **验证**：新增桌面 MIME 规则模拟（`.js` → `application/javascript`，`text/plain` 一律 502）的 Playwright 冒烟 7/7 通过：811×1147 canvas 出墨、419 个文字层 span、无 502/404、无 pageerror、无阅读器 console error；真实桌面客户端点「看原页」正常渲染原页。

## 0.5.4 PDF 原页渲染：公式、图形与版面按原样显示（Issue #45）

0.5.3 只提取了 PDF 的文字层，复杂公式、几何图形、表格和分页版面无法还原。本版本把原版 aha-tutor 的做法补齐到插件里：保留 PDF 原件，在界面内用离线 pdf.js 渲染真实页面。

- **保留 PDF 原件**：分片上传或一次性上传 PDF 后，插件把原始字节原子写入数据目录 `originals/<materialId>.pdf`，元数据（字节数、SHA-256、时间）存在新表 `material_originals`（schema 11）。删除资料时同时删除原件文件和表行；`material/drop-original` 只丢原件、保留文本。
- **离线 pdf.js 4.10.38 原页渲染**：`ui/pdfjs/` 内置 legacy 构建的 `pdf.min.js` 与 `pdf.worker.min.js`（随 Vite 构建从 `frontend/public/pdfjs/` 拷入，约 1.8 MB）。`material/places` 对保留原件的资料返回 `original: {bytes, sha256, mime}`，资料库「看原文」打开原页阅读器：canvas 按设备像素比绘制原页，上面叠加可选中的透明文字层（复制、划词、引用高亮、提问都继续可用）。公式、图形、表格、图片、页码版式都与原件一致。
- **严格 CSP 下的零网络加载**：平台给插件页面的 CSP 是 `default-src 'none'; script-src 'self'; connect-src 'none'`，`fetch`/XHR 会被拦。因此（1）原件字节不走 URL、不一次性过大传输，而是通过宿主分片接口 `material/original-part`（默认 2 MB、单次最多 3 MB，base64 后不超过平台 4 MiB 的响应帧上限）按需读取，前端用 pdf.js 的 `PDFDataRangeTransport` 把分片拼成任意区间，坏一个区间可重试，缩放/回翻命中缓存；（2）开启 `disableFontFace: true`，pdf.js 用 canvas 路径直接绘制 PDF 内嵌字体的字形轮廓，不依赖系统字体或标准字体文件，中文、数学符号和公式字形都按原样绘出；（3）旧式 CJK 编码（GBK/Big5/Shift-JIS 等）需要的 CMap 被预先打包成 168 个 ES 模块（`ui/pdfjs/cmaps/<name>.bcmap.js`），通过动态 `import()` 加载，属于脚本加载而非网络连接，不被 `connect-src 'none'` 拦截，也不走 Worker 内 `fetch`。界面不访问任何外部网络。
- **扫描件仍是明确边界**：没有文字层的扫描版 PDF 仍按 0.5.3 的规则提示 `scan-needs-vision`，不会把占位文字当正文；原件照常保存，后续可由视觉模型阅读，但本版本不做 OCR。
- **旧资料补上原件**：「看原文」对 0.5.3 及更早上传、没有保留原件的 PDF 显示文字页并提供「补上原件」。重新选择同一份 PDF 后走分片上传（`upload/begin` 带 `mode: "original"` 与 `materialId`，可跨重启续传；`upload/commit` 校验页数一致并重新读取文字，保住原资料 id、课程关联与学习进度），随后自动切回原页渲染。一次性 `material/attach-original` 保留兼容。
- **仍保留文字层用途**：每页正文继续存于 `material_pages`，用于全文搜索、摘要、备课与课堂引用；图像只负责「看得见公式和图形」，文字仍负责检索与教学编排。
- 新增后端测试：`material/original-part` 多片读取拼回与上传字节逐字节一致、范围裁剪与越界、`drop-original`、分片 `attach-original` 还原、跨重启保留、删除资料同时删原件；新增 `.syntropy/ui-e2e/pdf-render-smoke.mjs` 在严格 CSP 下用真实 ft 实例与真实 PDF 验证 canvas 出墨、页面比例、文字层、翻页与分片读取。

## 0.5.3 PDF 上传与资料阅读（Issue #43）

本版本修复了上传 PDF 时报「连不上 DSH」的问题，并让 PDF 真正可读、可检索、可引用：

- **分片上传，突破平台单次 1 MiB 限制**：平台网关对单次 `teacher.dsh` 的 `params` 有 1 MiB 上限，原先整份文件转 base64 放进一次 `material/upload`，超过约 750 KB 的 PDF 都会被拒。现在前端按 512 KiB 分片（base64 约 683 KB），依次调用 `upload/begin` → `upload/chunk` → `upload/commit`；插件端把分块暂存在数据目录 `uploads/<id>/`，在 SQLite `material_uploads` 记录已收分块，支持重发同一分块（幂等）、断点续传（进程重启后可继续），提交时按序拼回原始字节再走同一套入库流程。整份文件上限 200 MB，提交时会核对每一块的字节数，缺块或大小不符会给出明确提示。保留一次性 `material/upload` 以兼容旧页面。
- **PDF 正文按页解析**：新增纯 Go 的 PDF 文字层抽取（`pdf_extract.go`），逐页读取、清理控制字符，页数与每页正文写入新表 `material_pages`（schema 10），全部正文同时写入 `materials.content`，因此资料库的预览、全文搜索、学习工具和课程备课提示词都能直接用上 PDF 内容。与原版 aha-tutor 的分工一致：文件自带的文字由本机读取，模型不参与「认字」；页面没有文字（扫描件）时给出明确提示（`scan-needs-vision`），不会把占位符当成正文。
- **资料阅读器可用**：`material/places`、`material/place-text`、`material/books`、`material/locate` 不再返回空值：PDF 按页、其他文档按段落返回内容，教材页码可点击打开对应页并标记引用。没有 pdf.js 和原件文件时，页面阅读器直接显示该页文字并说明原因；`material/attach-original` 用同一份 PDF 重新读取文本，`material/drop-original` 如实返回当前资料。
- **错误不再误报「连不上 DSH」**：桥接层识别 `payload_too_large`、超时、会话失效与取消，分别给出中文提示；真正的连接失败仍显示连不上 DSH。
- 新增 `dsh_upload_test.go`：覆盖分块重组、重发幂等、缺块拒绝、超限拒绝、重启续传、取消清理，以及大于 1 MiB 的合成 PDF 与真实 PDF 的逐页解析、按页阅读与全文搜索。

## 0.5.2 教学流程对齐与稳定性

本版本按「一元一次方程」课程走完整教学流程后，修复了影响对齐的四处问题（Issue #41）：

- **课程进度与掌握度不再串课**：大纲条目（`ol-1-1-1`）和概念（`cpt-001`）原先按位置生成，多门课的前几讲会映射到同一个 DSH id，导致一门课勾选完成、答对随堂题后，其他课程也显示已完成、拿到同一份掌握度。现在所有对外暴露和存储的 DSH id 都带课程作用域前缀（`dsh_scope.go`），完成标记、学习位置、掌握度、错题与练习集都按课程隔离；旧版裸 id 的完成记录不再被误用。
- **确认课程（`course/confirm`）成为真实的后台任务**：与 DSH 一致，确认时按「项目说明 → 第一单元各讲练习」分阶段推进并持续报告 `done/total`，可取消，进程重启后可从 `job/resume` 续跑；完成时才把课程标记为 `ready`。项目说明会补全 brief、里程碑与评分标准；第一单元每讲由模型生成 5 道练习并写入 `practice_sets`，`course/get` 的 `ready.practice` 随之返回这些讲次。无大纲的课程（如未展开的系统课骨架）会被拒绝并提示先生成蓝图。
- **课堂随堂题真正写入学习数据**：在黑板课堂答对或答错随堂检查，现在会进入 `concept_mastery` 与 `mistakes`（通过新增的 `RecordLessonCheck`），不再只记一条 compat evidence。练习/测验/专项题作答也会按课程作用域的概念 id 落到同一份掌握度和错题本。`lesson/record` 响应里的 `mastery` 与 `recommendation` 只统计本课程的概念。
- **`ready.practice` 与练习集查找一致**：`lesson/practice`、`unit/quiz`、`concept/drill` 与 `lesson/record` 统一按课程作用域 id 和已关联课堂 id 查找练习集，首次生成与再次打开返回同一个集合，重启后仍能命中。
- 修复 `course/confirm` 首次生成练习时返回结构与前端期望不符（`value.quiz ?? value.sets?.[lessonId] ?? value.practice`）的问题。
- **未备课讲次的练习作答不再丢失**：`course/confirm` 会为第一单元的讲次提前生成练习集，此时讲次还没有白板课堂（没有 `lessons` 行）。此前给这类讲次的练习答错时，错题写入 `mistakes` 触发外键失败并回滚整个事务，作答与掌握度一起丢失。现在与 Go 练习路径一致：未关联课堂的练习集按独立练习处理，作答与掌握度照常记录，错题只在该讲备好课堂后才进入错题本。

## 0.5.0 对齐 DSH 的变化

本版本继续向 [dsh-aha-tutor](https://github.com/BaronCyrus/dsh-aha-tutor) 的页面与交互对齐，并补上真实模型下可工作的完整链路：

- **真实生成链路**：首页“帮我学习线性代数的课程”先通过 `teacher.craft_start` 生成访谈题；回答后所有课程规模都走可恢复的分阶段生成：先 `teacher.craft_skeleton` 生成紧凑骨架，再由 `teacher.craft_expand` 逐个单元生成并立即持久化大纲，确认开课后 `teacher.lesson_generate` 按讲生成白板课。骨架和每个单元展开都按课程规模设硬性讲数预算（精简 3–8、标准 10–20、完整 25–45、系统课 60–120 讲上限 160）；展开时提示词给出该单元硬上限，模型超写也会由后端裁剪到预算内，避免标准课被写成 50 讲。模型调用统一走 Node 本地 `agent.chat`；输出长度和推理强度由当前模型 profile 控制，插件不再传 `maxOutputTokens` 或强制 `reasoningEffort=none`。
- **KaTeX 公式渲染**：离线打包 KaTeX 0.16 与字体，黑板、随堂检查、练习、闪卡、讲解短片中的 `$…$`、`\(…\)`、`\[…\]` 都由 KaTeX 渲染，支持 `\mathbb`、`\frac`、上下标、矩阵、方程组等。
- **课堂对齐**：播放/暂停、上一步/下一步、倍速、声音、字幕、举手提问、换个讲法（5 种风格）、“这一步不对？”纠错与旁支 Preview 都可用，课堂时侧栏自动折叠为图标并悬浮提示。
- **新增页面**：
  - 学习计划里的考试可以进入 **备考页**（保存考试要求、生成模拟卷）；
  - **模拟卷页**支持限时倒计时、作答、自动保存、交卷评分、逐题解析与成绩持久化；
  - **关于页**展示版本、数据存储、隐私说明与 DSH 致谢；
  - **项目页**从课程“项目”标签进入，支持里程碑、评分标准、起始文件与提交项目说明（提交进入老师复核）。
- **导航**：首页、我的课程、即时答疑、资料库、学习工具、讲解短片、学习计划、我的画像、设置、关于，支持桌面折叠与窄屏底部导航。
- **长任务不静默失败**：界面持续显示阶段、耗时、流式文本、当前单元与停止按钮。宿主 300 秒请求窗口结束时，非用户主动取消会记录为“连接中断，可继续”，前端自动使用新的请求窗口继续，旧尝试标记为已接管；刷新页面后仍能从最新未完成任务恢复，不会重填访谈或重做已保存单元。
- **数据 schema 9**：新增 `craft_jobs` 表示可恢复的长任务进度，并保留 `papers`、`paper_answers`、`project_submissions`，兼容从 schema 3–8 原地升级。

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
- 和老师对话。插件自有对话页与侧边对话都读写插件自己的 `chat_messages` 表，发送后由插件进程通过 `agent.chat` 边生成边显示，停止时用 `agent.cancel` 或 app cancel 中止上游回合并保留已经生成的部分回复。

## 界面与通信

`ui/index.html` 是独立 HTML 入口，加载 `ui/app.js` 与 `ui/assets/` 下的样式和字体。界面源码位于 `frontend/`，由 `npm run build` 生成到 `ui/`。

界面通过宿主窄 preload 暴露的 `window.syntropyPluginApp.invoke(method, params, { signal })` 调用 manifest `app.api` 中唯一的前端网关 `teacher.dsh`，参数为 `{ endpoint, payload }`。`teacher.dsh` 在插件进程内把 aha-tutor 的 endpoint 适配到现有 `teacher.*` 服务与数据表，返回 `{ ok, value }` 或 `{ ok:false, error }`。页面运行在独立 Webview 沙箱中，CSP 的 `connect-src` 为 `'none'`，不直接访问网络、宿主 DOM 或任务上下文。

首页“开始”、示例课程、课堂“举手提问”“换个讲法”“订正”等操作先通过 `teacher.request_create` 持久化到 `agent_requests`，同时把对应提示发进插件自己的对话里由 `teacher.chat_send` 处理。不再存在“交给当前任务 Agent”的派发路径。

## 数据与版本

默认数据库位于：

```text
SYNTROPY_PLUGIN_DATA_DIR/teacher.db
```

数据库 schema 为 12。从 0.1.x/0.2.x 打开旧数据库时会自动添加课程、练习、闪卡、画像、请求表与 `chat_messages` 表；0.3.0 的 schema 3 会原地升级到 4，为对话消息补上单调插入序号，并为既有讲次补上课程关联字段；0.5.3 的 schema 10 新增 `material_pages`（PDF 逐页正文）与 `material_uploads`（分片上传暂存）；0.5.4 的 schema 11 新增 `material_originals`（保留的 PDF 原件元数据，字节存放在数据目录 `originals/<materialId>.pdf`），并为 `material_uploads` 增加 `mode`/`material_id` 两列以支持分片「补上原件」；0.6.0 的 schema 12 新增 `exam_assessments` 与 `exam_attempts` 两张表用于独立考试系统。

插件使用 WAL、外键、busy timeout 和单写者约束。课程、练习、闪卡、课堂数据与插件对话写入同一个长期保存的数据目录。

## 目录

```text
plugins/ai-teacher-board/
  agent.md                       # 可选 Agent 工具调用规范
  cmd/ai-teacher-board/          # stdio JSONL v2 服务入口
  internal/course/               # 课程蓝图模型
  internal/practice/             # 练习集与公开题面
  internal/flashcard/            # 闪卡与间隔复习调度
  internal/workbench/            # 学员画像、Agent 请求与对话模型
  internal/lesson/               # 讲次、板书与评分
  internal/mastery/              # 概念掌握度更新
  internal/service/              # teacher.* 方法与插件自有聊天处理
  internal/storage/sqlite/       # SQLite 持久化与迁移
  frontend/                      # aha-tutor React 前端源码（Vite）
  ui/index.html                  # 独立 HTML 应用入口
  ui/app.js                      # 前端构建产物（由 frontend 生成）
  ui/assets/                     # 构建出的样式、KaTeX 字体与静态图片
  ui/fonts/                      # 构建出的手写字体与许可证
  syntropy.plugin.yaml           # V2 清单、app.api 与 Agent 工具声明
```

## 本地验证

在插件目录执行：

```powershell
cd frontend
npm ci
npm run build

cd ..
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
dist/ai-teacher-board-0.6.2.syp
```

## 方法

| 方法 | 用途 |
| --- | --- |
| `teacher.chat_list` / `chat_send` / `chat_clear` | 插件自有对话历史、发送与清空 |
| `teacher.status` | 数据库 schema、讲次、课堂、待复核和错题统计 |
| `teacher.sample_create` | 创建内置勾股定理示例讲次 |
| `teacher.course_create` / `course_update` / `course_get` / `course_list` / `course_import` | 课程蓝图、进度与 DSH 课程包导入 |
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
| `teacher.craft_start` / `craft_blueprint` / `craft_skeleton` / `craft_expand` | 访谈题、可编辑课程蓝图与逐单元系统课展开 |
| `teacher.blueprint_revise` / `blueprint_apply` | 按学习者意见修订蓝图并应用待确认提案 |
| `teacher.sheet_create` | 保存单元知识速查表 |
| `teacher.chat_append` | 追加插件自有对话消息 |
| `teacher.job_get` / `job_list` / `job_cancel` / `job_resume` | 长任务进度查询、取消与断点续跑 |
| `teacher.lesson_generate` | 按课程大纲生成并持久化一讲白板课 |
| `teacher.lesson_aside` / `aside_list` | 举手提问、换个讲法、纠错旁支 |
| `teacher.assist_generate` | 即时答疑的白板讲解 |
| `teacher.material_upload` / `material_get` / `material_delete` / `material_digest` | 资料库与长文档消化 |
| `teacher.studio_generate` / `studio_list` / `studio_get` / `studio_delete` | 速查表、笔记、闪卡、测验 |
| `teacher.short_generate` / `short_list` / `short_get` | 讲解短片 |
| `teacher.settings_get` / `settings_update` / `plan_save` / `plan_add_exam` / `plan_remove_exam` / `plan_toggle_item` / `exam_notes` | 设置与学习计划 |
| `teacher.paper_create` / `paper_list` / `paper_start` / `paper_get` / `paper_answer` / `paper_finish` / `paper_delete` | 限时模拟卷、交卷评分与解析 |
| `teacher.project_get` / `project_submit` | 课程项目的详情与提交 |
| `teacher.assessment_list` / `assessment_get` / `assessment_create` / `assessment_update` / `assessment_delete` | 独立考试系统的列表、详情、创建、编辑与删除 |
| `teacher.assessment_generate` | 调用 `agent.run` 从关联课程与上传资料生成考题，结果通过 `teacher.exam_submit_items` 回写 |
| `teacher.assessment_start` / `assessment_answer` / `assessment_submit` / `assessment_regrade` / `assessment_reset` | 限时作答（服务端截止时间与恢复）、交卷、智能体判卷与重考 |
| `teacher.exam_workdir_list` / `exam_workdir_read` / `exam_submit_items` / `exam_grading_context` / `exam_submit_grades` | `agent.tools` 回调：读取考试工作目录、回写题目与成绩（不对 app.api 暴露） |

## DSH 前端网关（teacher.dsh）

`app.api` 只向页面暴露一个 `teacher.dsh` 方法。页面每次调用都携带 `endpoint` 与 `payload`，插件按 aha-tutor 原接口的返回形状适配，包括课堂、练习与闪卡、资料库、速查表、学习计划、学习画像、模拟考试、设置和导出。长耗时动作返回 `{ job }`，页面通过 `job/get` 轮询直至完成。

以下能力在平台插件内由现有服务实现：课程创建与系统课骨架展开、蓝图与骨架修订提案、教材目录对照与补全、讲次改写与先修补讲、白板课堂与即时答疑、模拟卷评分、项目提交、学习计划与画像持久化。

以下能力因平台边界暂不可用，页面已相应隐藏或返回明确的 `aha-tutor/unsupported` 错误，不会崩溃：云端 TTS（`tts/speak`）、语音转写（`speech/transcribe`）、BYOK 密钥保存（`settings/set-key`）、内置示例课程导入（`samples/import`）。语音朗读保留系统 `SpeechSynthesis` 浏览器语音；密钥不会写入数据库或日志。

## 当前边界

- `teacher.chat_send` 使用 Node 本地 `agent.chat` 能力，把 `delta` 事件转发给页面；页面停止时通过 app cancel / `agent.cancel` 中断上游模型调用，已生成的部分回复以 `cancelled:true` 返回并落库。模型不可用时返回 `ok:false` 与错误原因，不会把消息写进宿主任务。
- 备课与复核既可由插件对话页触发模型，也可由具备授权工具的 Agent 通过 `agent.tools` 调用。
- 本地语音朗读使用系统 `SpeechSynthesis`。环境不支持语音时仍可播放板书并阅读字幕。
- 首页附件读取上限为 250 KB 的单文件，文本内容最多保留 200 KB。二进制文件只保存名称、类型和大小，不做 OCR。
- 当前没有课程删除、答案历史覆写或内置示例课程导入接口。新增内容通过追加和方法化写入保留既有学习证据。

## 考试系统（0.6.0 起，schema 12；0.6.1 更新出题与回退）

左侧导航新增「考试系统」。每场考试可以单独设置时长（1–600 分钟）、可选的开始时间与最晚交卷时间、及格分和考试说明，并可关联一门课程或上传 PDF、DOCX、TXT、Markdown 等资料。

- **出题**：`teacher.assessment_generate` 优先通过 Node 本地 `agent.run` 驱动出题智能体。插件把每个附件保存到 `<数据目录>/exams/<examId>/work/`，同时写出抽取文本、`manifest.md`、`course.md` 与 `exam.md`。智能体用一个动态工具 `call_v2_plugin` 调用 manifest `agent.tools` 中的 `teacher.exam_workdir_list`、`teacher.exam_workdir_read` 读取资料，再调用 `teacher.exam_submit_items` 回写题目；服务校验题型、答案和分值并持久化。
- **上传资料按原题全量整理（0.6.1）**：有上传资料时不存在「出题数量」与「重点范围」，题量等于资料中的原题总数，要求不增不删、不合并、不拆分，保持原顺序、原题型、原选项、原分值与答案，参考答案页不算考题。只有没有上传资料、按课程或说明出题时才使用出题数量。
- **无 Agent grant 时的单轮回退（0.6.1）**：桌面插件应用以用户身份调用，没有绑定 Agent grant，`agent.run` 会被宿主直接拒绝。出题与判卷捕获该错误后，回退到一轮无工具的 `agent.chat`，把工作目录中的资料全文或题目、参考答案、评分标准与考生答案嵌入提示词，仅要求模型返回 `items` / `grades` JSON，再走相同的校验与持久化。资料文本合计超过 1 MiB 时显式报错，不截断。
- 完整的提示词、字段约定与工具名写在 `agent.md` 的「0.6.0 考试系统、工作目录与 `agent.run`」章节（含 0.6.1 补充）以及 `internal/service/assessment_agent.go` 与 `internal/service/assessment_fallback.go` 的 system prompt 中。
- **富媒体题面**：题干与选项使用 `RichText`（Markdown 表格、`$...$` / `$$...$$` LaTeX 公式、代码、列表），图形使用题目的 `svg`（前端白名单过滤）或 `plot`（函数图数据 → `plotSvg`）。表格样式已补进插件独立样式表。
- **限时作答与恢复**：`teacher.assessment_start` 把实际截止时间 `min(startedAt + durationMinutes, exam.deadlineAt)` 持久化到 `exam_attempts`；答案逐题自动保存。页面倒计时归零自动交卷；刷新页面会恢复剩余时间与已存答案；服务端在截止后收到的保存/开始请求也会触发自动交卷。
- **智能体判卷**：`teacher.assessment_submit` 保存作答后创建 `exam_grade` 持久任务并调用 `agent.run`（无 Agent grant 时回退到一轮无工具的 `agent.chat`，把完整题目与考生答案嵌入提示词）。判卷智能体用 `teacher.exam_grading_context` 或工作目录里的 `questions.json` / `answers.json` 读取题目、参考答案、评分要点与考生答案，逐题给分（0 到该题满分、可给部分分）并写中文反馈，再调用 `teacher.exam_submit_grades` 回写。服务端夹紧分数、按 `itemId` 去重后汇总总分，未回写的题记 0 分并标 `needsReview`。若模型不可用或没有返回可解析的成绩，答案与确定性客观题得分仍会保留（`gradedBy:"auto"`），主观题记 0 分并标 `needsReview`，尝试状态为 `grading_failed` 且不会显示为及格；任务带明确错误返回，页面展示“智能体判卷未完成”并提供“重新判卷”，重试会重新调用 `agent.run`。
- **公开视图不泄题**：`assessment_get` 在交卷前返回移除答案、评分要点和解析的考生视图；交卷后返回完整题目与逐题成绩报告。
- **上传**：`upload/begin` 支持 `mode:"assessment"` + `materialId:<examId>`，沿用 200 MB 与 512 KiB 分块限制。PDF 读文字层（扫描件给警告，不做 OCR），DOCX 读 `word/document.xml`，旧版二进制 `.doc` 提示另存为 `.docx` 或 PDF。
- **边界**：`agent.run` 的临时 workspace 由 Node 隔离创建，插件无法指定该目录；本实现用插件自己的持久工作目录 + `agent.tools` 回调实现“附件放工作目录、智能体整理后通过接口回写”。`agent.run` 需要运行时授予 Agent grant 与 `agent.run` 权限，桌面端未绑定 Agent 时会自动回退到无工具的 `agent.chat` 单轮模式（资料以文本全文嵌入提示词）；若模型本身也不可用，出题返回明确原因，判卷保留作答与客观题预判分并标记 `grading_failed`。
- **错误提示**：`failed` 类任务错误直接展示后端给出的真实原因，不再统一替换为「出了点问题，请稍后再试。」。
