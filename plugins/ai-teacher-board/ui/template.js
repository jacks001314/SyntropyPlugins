export const template = String.raw`<div class="app">
  <aside class="sidebar" aria-label="AI 教师黑板导航">
    <button class="brand" type="button" data-view="home" aria-label="返回首页">
      <span class="brand-mark" aria-hidden="true"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M9 18h6M10 22h4M8.2 14.4A6 6 0 1 1 15.8 14.4c-.8.6-1.3 1.3-1.3 2.6h-5c0-1.3-.5-2-1.3-2.6Z"/></svg></span>
      <span class="brand-copy"><strong>AI Teacher Board</strong><small>开窍 · AI 私人老师</small></span>
    </button>
    <button class="sidebar-fold" type="button" id="sidebar-fold" aria-label="折叠导航" title="折叠导航">«</button>
    <div class="sidebar-tip" id="sidebar-tip" hidden></div>
    <nav class="main-nav">
      <button class="nav-item active" type="button" data-view="home"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M3 10.5 12 3l9 7.5V21a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1Z"/></svg></span><span>首页</span></button>
      <button class="nav-item" type="button" data-view="courses"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2Z"/></svg></span><span>我的课程</span></button>
      <button class="nav-item" type="button" data-view="assist"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M21 15a4 4 0 0 1-4 4H8l-5 3V7a4 4 0 0 1 4-4h10a4 4 0 0 1 4 4Z"/></svg></span><span>即时答疑</span></button>
      <button class="nav-item" type="button" data-view="library"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2Z"/></svg></span><span>资料库</span></button>
      <button class="nav-item" type="button" data-view="studio"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="m12 3 1.6 4.4L18 9l-4.4 1.6L12 15l-1.6-4.4L6 9l4.4-1.6Z"/><path d="m19 15 .8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8Z"/></svg></span><span>学习工具</span></button>
      <button class="nav-item" type="button" data-view="shorts"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="14" rx="3"/><path d="m10 9 5 3-5 3Z"/></svg></span><span>讲解短片</span></button>
      <button class="nav-item" type="button" data-view="plan"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="18" rx="2"/><path d="M16 2v4M8 2v4M3 10h18"/></svg></span><span>学习计划</span></button>
      <button class="nav-item" type="button" data-view="profile"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/></svg></span><span>我的画像</span></button>
      <button class="nav-item" type="button" data-view="settings"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.01a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.01a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"/></svg></span><span>设置</span></button>
      <button class="nav-item" type="button" data-view="about"><span class="nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="10"/><path d="M12 16v-4M12 8h.01"/></svg></span><span>关于</span></button>
    </nav>
  </aside>

  <main class="workspace">
    <header class="topbar">
      <div class="topbar-copy">
        <p class="eyebrow" id="top-eyebrow">开窍 · AI 私人老师</p>
        <h1 id="top-title">开窍 · AI 私人老师</h1>
      </div>
      <div class="topbar-actions">
        <button class="btn ghost small" id="refresh" type="button">刷新</button>
        <button class="btn ghost small" id="top-export" type="button" hidden>导出讲义</button>
      </div>
    </header>
    <div id="global-job-panel" class="handoff-note job-panel global-job-panel" hidden></div>

    <div class="content">
      <section class="view active home-view" id="view-home" aria-label="首页">
        <section class="hero-card">
          <div class="hero-heading">
            <div>
              <h2>今天想把什么弄懂？</h2>
              <p>说出你想学的东西，或者丢一本教材进来。我会先了解你，再为你量身做一门课，在白板上一步步讲给你听。</p>
            </div>
          </div>
          <div class="composer">
            <textarea id="home-goal" rows="4" aria-label="学习目标" placeholder="比如：三周内搞懂线性代数里的特征值 ｜ 把这份讲义变成一门课 ｜ 量子隧穿到底是怎么回事"></textarea>
            <div class="composer-foot">
              <div class="composer-tools">
                <button class="pill-btn" type="button" id="add-materials"><span>＋</span> 添加资料</button>
                <button class="pill-btn research-button" type="button" id="research-materials" aria-pressed="false"><span class="globe">◎</span> 联网查资料</button>
                <input id="home-files" type="file" hidden multiple>
                <span class="attachment-note" id="attachment-note"></span>
              </div>
              <div class="composer-actions">
                <button class="text-action" type="button" id="home-skip">跳过提问，直接出课</button>
                <button class="btn primary" type="button" id="home-submit">开始</button>
              </div>
            </div>
          </div>
          <div class="mode-row" id="home-modes" role="tablist" aria-label="学习模式">
            <button class="mode active" type="button" data-mode="course" role="tab"><span aria-hidden="true">🎓</span>定制一门课</button>
            <button class="mode" type="button" data-mode="explain" role="tab"><span aria-hidden="true">💡</span>讲个概念</button>
            <button class="mode" type="button" data-mode="solve" role="tab"><span aria-hidden="true">🧮</span>陪我解题</button>
            <button class="mode" type="button" data-mode="visualize" role="tab"><span aria-hidden="true">📐</span>画出来看看</button>
            <button class="mode" type="button" data-mode="digest" role="tab"><span aria-hidden="true">📚</span>消化长文档</button>
            <button class="mode" type="button" data-mode="short" role="tab"><span aria-hidden="true">🎬</span>两分钟短片</button>
          </div>
          <div class="handoff-note" id="handoff-note" hidden></div>
        </section>

        <section class="section-block" id="intake-section" hidden aria-live="polite">
          <div class="section-heading">
            <div><h2 id="intake-title">先认识一下你</h2><p id="intake-subtitle">回答几个问题，老师会按你的基础和目标来设计课程。</p></div>
            <button class="link-button" type="button" id="intake-cancel">取消</button>
          </div>
          <div class="intake-card" id="intake-card"></div>
        </section>

        <section class="section-block">
          <div class="section-heading">
            <div><h2>继续学习</h2></div>
            <button class="link-button" type="button" data-view="courses">全部课程 →</button>
          </div>
          <div class="continue-grid" id="continue-grid"></div>
        </section>

        <section class="section-block">
          <div class="section-heading">
            <div><h2>今天的安排</h2></div>
            <button class="link-button" type="button" data-view="plan">学习计划 →</button>
          </div>
          <div class="schedule-list" id="today-list"></div>
        </section>

        <section class="section-block">
          <div class="section-heading">
            <div><h2>示例课程</h2></div>
          </div>
          <div class="sample-grid" id="sample-grid"></div>
        </section>

        <section class="section-block" id="pending-section" hidden>
          <div class="section-heading"><div><h2>等待老师处理</h2></div></div>
          <div class="request-list" id="pending-list"></div>
        </section>
      </section>

      <section class="view" id="view-courses" aria-label="我的课程">
        <div class="section-heading page-heading">
          <div><p class="eyebrow accent">学习库</p><h2>我的课程</h2><p>课程蓝图、讲次进度和课堂学习都会保存在本机。</p></div>
          <label class="search-field"><span>搜索</span><input id="course-search" type="search" placeholder="课程、单元或知识点"></label>
        </div>
        <div class="course-grid" id="course-grid"></div>
      </section>

      <section class="view" id="view-course" aria-label="课程详情">
        <div class="course-detail-head" id="course-detail-head"></div>
        <div class="course-edit-entry" id="course-edit-entry"></div>
        <div id="course-job-panel" class="course-job-panel" hidden></div>
        <div id="course-editor" class="course-editor" hidden></div>
        <div class="course-detail-grid">
          <div id="course-outline" class="outline-stack"></div>
          <aside class="detail-sidebar">
            <section class="panel"><h3>课程资料</h3><div id="course-materials" class="stack"></div></section>
            <section class="panel"><h3>学习节奏</h3><div id="course-settings" class="meta-list"></div></section>
          </aside>
        </div>
      </section>

      <section class="view" id="view-practice" aria-label="练习与复习">
        <div class="section-heading page-heading">
          <div><p class="eyebrow accent">主动回忆</p><h2>练习与复习</h2><p>到期错题、单元测验、闪卡和知识点掌握都在这里。</p></div>
          <button class="btn small" type="button" id="review-mistakes">开始复习</button>
        </div>
        <div class="practice-overview">
          <section class="metric-card"><span>到期闪卡</span><strong id="due-card-count">0</strong><small>按间隔重复安排</small></section>
          <section class="metric-card"><span>待回练错题</span><strong id="due-mistake-count">0</strong><small>第二天起再练</small></section>
          <section class="metric-card"><span>待老师复核</span><strong id="pending-review-count">0</strong><small>简答与过程题</small></section>
        </div>
        <div class="practice-layout">
          <section class="panel">
            <div class="panel-heading"><h3>练习集</h3><span class="muted" id="practice-count">0 组</span></div>
            <div id="practice-list" class="stack"></div>
          </section>
          <section class="panel">
            <div class="panel-heading"><h3>到期闪卡</h3><span class="muted" id="flashcard-count">0 张</span></div>
            <div id="flashcard-session"></div>
          </section>
        </div>
        <section class="panel spaced">
          <div class="panel-heading"><h3>知识点掌握</h3><span class="muted" id="mastery-count">0 个</span></div>
          <div id="mastery-list" class="mastery-grid"></div>
        </section>
      </section>

      <section class="view" id="view-plan" aria-label="学习计划">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">学习计划</p><h2>把时间留给真正要学的内容</h2><p>按每周可用时间、考试日期、未完成讲次和到期复习自动排程。</p></div><button class="btn small ghost" id="plan-refresh" type="button">重新排程</button></div>
        <section class="panel plan-config">
          <label class="search-field"><span>每周可学时间</span><select id="plan-weekly"><option value="60">60 分钟</option><option value="120">120 分钟</option><option value="180">180 分钟</option><option value="240">240 分钟</option><option value="300">300 分钟</option><option value="420">420 分钟</option><option value="600">600 分钟</option></select></label>
          <div class="plan-days-picker"><span>学习日</span><div id="plan-study-days" class="mode-row">周一到周日</div></div>
          <button class="btn small primary" type="button" id="plan-save">保存计划</button>
        </section>
        <div class="plan-summary" id="plan-summary"></div>
        <section class="panel plan-exams">
          <div class="panel-heading"><h3>考试与截止日期</h3><span class="muted tiny">临近考试时提高复习比重</span></div>
          <div id="plan-exam-list" class="stack"></div>
          <form id="plan-exam-form" class="plan-exam-form">
            <input id="plan-exam-title" type="text" placeholder="考试名称，例如：线性代数期末考">
            <input id="plan-exam-day" type="date">
            <select id="plan-exam-course"><option value="">不限课程</option></select>
            <button class="btn small primary" type="submit">＋ 添加考试</button>
          </form>
        </section>
        <div class="plan-days" id="plan-days"></div>
      </section>

      <section class="view" id="view-library" aria-label="资料库">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">学习资料</p><h2>资料库</h2><p>上传讲义、笔记或教材文本，老师会保存并用来做速记、笔记、闪卡和测验。</p></div><button class="btn small primary" type="button" id="material-add">＋ 添加资料</button></div>
        <div class="library-layout">
          <div class="stack">
            <div class="library-toolbar"><input id="material-search" type="search" placeholder="按标题、主题或内容搜索资料…" aria-label="搜索资料"><input id="material-files" type="file" hidden multiple accept=".txt,.md,.csv,.json,.html,.xml,.tex,.pdf"><button class="btn small" type="button" id="material-url">🔗 添加链接</button></div>
            <div class="library-grid" id="material-list"></div>
          </div>
          <aside class="panel library-side"><h3>本地资料库</h3><p class="muted tiny">文本资料保存在插件自己的 SQLite 数据库里，刷新后仍能打开并继续消化。支持 TXT、Markdown、CSV、JSON、HTML 等文本文件；大文件会截取前 200 KB。</p><div class="library-stats" id="material-stats"></div><div class="stack" id="material-folders"><button type="button" class="chip-button active" data-material-filter="all">全部资料</button><button type="button" class="chip-button" data-material-filter="digested">已消化</button><button type="button" class="chip-button" data-material-filter="course">关联课程</button></div><p class="muted tiny">打开一份资料即可生成速记、学习笔记、速查表、闪卡或测验。</p></aside>
        </div>
      </section>

      <section class="view" id="view-profile" aria-label="我的画像">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">因材施教</p><h2>我的画像</h2><p>老师会据此调整先备知识、讲解方式、练习难度和复习节奏。</p></div></div>
        <form class="profile-form" id="profile-form">
          <section class="panel">
            <label class="field"><span>怎么称呼你</span><input id="profile-name" maxlength="120" placeholder="例如：小林"></label>
            <label class="field"><span>学习目标</span><textarea id="profile-goals" rows="4" placeholder="每行一条"></textarea></label>
            <label class="field"><span>讲解偏好</span><textarea id="profile-preferences" rows="3" placeholder="例如：先看图再看公式"></textarea></label>
          </section>
          <section class="panel">
            <label class="field"><span>擅长</span><textarea id="profile-strengths" rows="4" placeholder="每行一条"></textarea></label>
            <label class="field"><span>需要加强</span><textarea id="profile-weaknesses" rows="4" placeholder="每行一条"></textarea></label>
            <label class="field"><span>老师备忘</span><textarea id="profile-notes" rows="3"></textarea></label>
          </section>
          <div class="form-actions"><button class="btn primary" type="submit">保存画像</button></div>
        </form>
      </section>

      <section class="view chat-view" id="view-chat" aria-label="和老师对话">
        <div class="section-heading page-heading">
          <div><p class="eyebrow accent">私人对话</p><h2>和老师聊聊</h2><p>消息和回答都保存在本插件自己的数据库里。</p></div>
          <button class="btn small ghost" id="chat-clear" type="button">清空记录</button>
        </div>
        <section class="panel chat-panel">
          <div class="chat-messages" id="chat-messages" aria-live="polite"></div>
          <form class="chat-composer" id="chat-form">
            <textarea id="chat-input" rows="3" placeholder="问老师一个正在卡住的问题…" maxlength="8000"></textarea>
            <div class="composer-actions">
              <span class="muted tiny" id="chat-state">消息保存在插件自己的数据库</span>
              <span class="chat-actions"><button class="btn ghost" id="chat-stop" type="button" hidden>停止</button><button class="btn primary" id="chat-send" type="submit">发送</button></span>
            </div>
          </form>
        </section>
      </section>

      <section class="view classroom-view" id="view-classroom" aria-label="课堂">
        <div class="classroom-top">
          <button class="btn small ghost" type="button" data-view="courses">← 返回课程</button>
          <div class="classroom-heading"><span class="eyebrow" id="board-kicker">准备上课</span><strong id="classroom-title">AI 教师黑板</strong></div>
          <div class="classroom-actions">
            <button class="btn small ghost" type="button" id="open-help">课堂导览</button>
            <button class="btn small ghost" type="button" id="export-lesson">导出讲义</button>
            <button class="btn small ghost" type="button" id="open-practice">去做练习</button>
          </div>
        </div>
        <div class="classroom-layout">
          <div class="stage">
            <section class="board-shell">
              <div class="board-head">
                <div><p class="board-kicker" id="board-unit">个人课堂</p><h2 class="board-title" id="board-title">让一个知识点真正讲清楚</h2></div>
                <span class="board-step-chip" id="board-step-chip">未开始</span>
              </div>
              <div class="board-body" id="board-body"></div>
            </section>
            <div class="caption-bar" id="caption-bar" aria-live="polite">打开一门课，老师会在这里边讲边写。</div>
            <div class="board-controls">
              <button class="control" id="prev-step" type="button" title="上一步" aria-label="上一步">⏮</button>
              <button class="control play" id="play-step" type="button">▶ 播放</button>
              <button class="control" id="next-step" type="button" title="下一步" aria-label="下一步">⏭</button>
              <span class="stepprint" id="step-print">第 0 / 0 步</span>
              <select class="speed" id="speed" aria-label="讲解速度"><option value="0.75">0.75×</option><option value="1" selected>1×</option><option value="1.25">1.25×</option><option value="1.5">1.5×</option><option value="2">2×</option></select>
              <button class="control chip-control active" id="class-voice" type="button" aria-pressed="true">🔊 声音开</button>
              <button class="control chip-control active" id="class-captions" type="button" aria-pressed="true">CC 字幕</button>
              <button class="control chip-control" id="class-hand" type="button">✋ 举手</button>
              <span class="class-menu-anchor">
                <button class="control chip-control" id="class-reexplain" type="button" aria-expanded="false">🔄 换个讲法</button>
                <div class="class-menu" id="reexplain-menu" hidden>
                  <button type="button" data-reexplain-style="analogy">生活类比</button>
                  <button type="button" data-reexplain-style="visual">画图看看</button>
                  <button type="button" data-reexplain-style="example">多举例子</button>
                  <button type="button" data-reexplain-style="simpler">讲得更简单</button>
                  <button type="button" data-reexplain-style="deeper">讲得更深入</button>
                </div>
              </span>
              <button class="control chip-control" id="class-challenge" type="button">🧐 这一步不对？</button>
              <button class="control" id="replay" type="button" title="重播本步板书" aria-label="重播本步板书">↻</button>
            </div>
            <div id="check-slot"></div>
          </div>
          <aside class="classroom-side">
            <section class="panel">
              <div class="panel-heading"><h3>课堂要点</h3><small id="goal-count">0/0</small></div>
              <ul class="goals" id="goal-list"><li class="goal"><span class="goal-index">1</span><span>等待课程载入</span></li></ul>
              <div class="progress-track"><div class="progress-fill" id="progress-fill" style="width:0%"></div></div>
              <div class="progress-meta"><span id="progress-label">0%</span><span id="progress-detail">尚未开始</span></div>
            </section>
            <section class="panel">
              <div class="panel-heading"><h3>讲解记录</h3><small id="transcript-count">0 步</small></div>
              <div class="transcript" id="transcript"><p class="muted tiny">课堂开始后，可在这里跳回任意一步。</p></div>
            </section>
            <section class="panel ask-panel">
              <div class="panel-heading"><h3>有问题就问</h3><span class="muted tiny">老师在白板上回答</span></div>
              <div class="quick-actions">
                <button class="chip-button" type="button" data-request-kind="question">举手提问</button>
                <button class="chip-button" type="button" data-request-kind="reexplain">换个讲法</button>
                <button class="chip-button" type="button" data-request-kind="correction">这一步不对？</button>
              </div>
              <textarea id="classroom-question" rows="3" placeholder="写下你还没想通的地方"></textarea>
              <div class="composer-actions"><span class="muted tiny" id="request-kind-label">举手提问</span><button class="btn small primary" type="button" id="send-classroom-request">交给老师</button></div>
            </section>
            <section class="panel"><div class="inline-stat"><div class="stat"><strong id="stat-due">0</strong><span>待回练错题</span></div><div class="stat"><strong id="stat-pending">0</strong><span>待老师复核</span></div></div></section>
          </aside>
        </div>
      </section>

      <section class="view" id="view-assist" aria-label="即时答疑">
        <div class="section-heading page-heading">
          <div><p class="eyebrow accent">即时答疑</p><h2>问一个正在卡住的问题</h2><p>讲个概念、陪我解题、画出来看看：老师会用可播放的板书一步步讲清楚，并保存每次答疑。</p></div>
        </div>
        <div class="assist-layout">
          <section class="stack">
            <div id="assist-classroom-host"></div>
            <div class="panel assist-panel">
              <div class="mode-row" id="assist-modes" role="tablist" aria-label="答疑模式">
                <button class="mode active" type="button" data-assist-mode="explain"><span>💡</span>讲个概念</button>
                <button class="mode" type="button" data-assist-mode="solve"><span>🧮</span>陪我解题</button>
                <button class="mode" type="button" data-assist-mode="visualize"><span>📈</span>画出来看看</button>
              </div>
              <div class="assist-composer">
                <textarea id="assist-input" rows="3" placeholder="比如：为什么特征向量方向不变？ / 帮我检查这个推导…"></textarea>
                <div class="composer-actions"><span class="muted tiny" id="assist-mode-note">讲个概念 · 老师会用板书回答</span><button class="btn small ghost" type="button" id="assist-new">新对话</button><button class="btn small primary" type="button" id="assist-send">提问</button></div>
              </div>
            </div>
          </section>
          <aside class="panel assist-history"><h3>答疑记录</h3><p class="muted tiny">每次答疑会保存在插件自己的数据库里，点下面的问题可以打开完整板书继续追问。</p><div id="assist-history-list" class="stack"></div></aside>
        </div>
      </section>

      <section class="view" id="view-studio" aria-label="学习工具">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">学习工具</p><h2>把知识变成可复习的材料</h2><p>速查表、闪卡、测验和笔记，按你正在学的课程生成并保存。</p></div></div>
        <section class="studio-layout">
          <div class="panel studio-source">
            <div class="studio-source-row"><label class="search-field"><span>资料来源</span><select id="studio-course"><option value="">仅用资料库</option></select></label><label class="search-field"><span>聚焦主题</span><input id="studio-focus" type="text" placeholder="例如：特征值、正交投影（可留空）"></label></div>
            <div class="studio-picked" id="studio-picked">未选择资料时会优先使用当前已确认课程的单元内容或自动选择最近一份资料。</div>
          </div>
          <div class="tool-grid" id="studio-tools">
            <button class="tool-card" type="button" data-studio="sheet"><span class="tool-emoji">📑</span><strong>做速查表</strong><small>把单元或资料里的公式、定义、易错点压成一页。</small></button>
            <button class="tool-card" type="button" data-studio="cards"><span class="tool-emoji">🃏</span><strong>生成闪卡</strong><small>按间隔重复复习，也可以从资料库生成独立卡组。</small></button>
            <button class="tool-card" type="button" data-studio="notes"><span class="tool-emoji">📒</span><strong>整理笔记</strong><small>生成结构化学习笔记，刷新后仍保存在工作室。</small></button>
            <button class="tool-card" type="button" data-studio="quiz"><span class="tool-emoji">📝</span><strong>生成测验</strong><small>从单元出题并开始作答，或从资料库生成练习。</small></button>
          </div>
          <div id="studio-result" class="studio-result"></div>
        </section>
      </section>

      <section class="view" id="view-shorts" aria-label="讲解短片">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">讲解短片</p><h2>两分钟看懂一个知识点</h2><p>把一个概念压成短小的白板讲解，适合课前预习或课后回顾。</p></div></div>
        <div class="shorts-layout">
          <section class="panel shorts-panel">
            <div class="shorts-composer"><input id="shorts-topic" type="text" placeholder="想听哪一两分钟的讲解？例如：什么是特征值"/><input id="shorts-url" type="text" placeholder="或粘贴文章链接（可选）"/><button class="btn primary small" type="button" id="shorts-make">生成短片</button></div>
            <div id="shorts-stage" class="shorts-stage"><div class="empty-inline">输入一个主题，老师会生成可播放的白板短片。</div></div>
          </section>
          <aside class="panel shorts-history"><h3>短片记录</h3><div id="shorts-history-list" class="stack"></div></aside>
        </div>
      </section>

      <section class="view" id="view-project" aria-label="项目">
        <div class="section-heading page-heading">
          <div><p class="eyebrow accent">实战项目</p><h2 id="project-title">项目</h2><p id="project-meta">把课程里学到的知识用在一个真实任务上。</p></div>
          <div class="toolbar"><button class="btn small ghost" type="button" id="project-back">← 返回课程</button></div>
        </div>
        <div class="project-detail-layout">
          <div class="stack" id="project-detail-main"></div>
          <aside class="panel project-submit-panel">
            <h3>提交项目</h3>
            <p class="muted tiny">写下完成情况、关键结果或代码链接。提交会保存到项目记录，供老师复核。</p>
            <textarea id="project-notes" rows="7" placeholder="例如：完成了 SVD 压缩，保留前 10 个奇异值，峰值信噪比 32 dB…"></textarea>
            <div class="composer-actions"><span class="muted tiny" id="project-submit-state">保存在本机</span><button class="btn small primary" type="button" id="project-submit">提交项目</button></div>
          </aside>
        </div>
      </section>

      <section class="view" id="view-exam" aria-label="备考">
        <div class="section-heading page-heading">
          <div><p class="eyebrow accent">备考</p><h2 id="exam-title">考试准备</h2><p id="exam-meta">从学习计划中的考试进入，在这里准备要求、模拟卷和错题。</p></div>
          <div class="toolbar"><button class="btn small ghost" type="button" data-view="plan">← 返回计划</button></div>
        </div>
        <div class="exam-layout">
          <section class="panel exam-requirements">
            <div class="panel-heading"><h3>考试要求与范围</h3><span class="muted tiny">来自学校通知、老师要求或你自己的目标</span></div>
            <textarea id="exam-notes" rows="7" placeholder="写下考试范围、题型、分值、注意事项…"></textarea>
            <div class="composer-actions"><span class="muted tiny" id="exam-notes-state">保存在本机</span><button class="btn small primary" type="button" id="exam-notes-save">保存要求</button></div>
          </section>
          <section class="panel exam-papers">
            <div class="panel-heading"><h3>模拟卷</h3><span class="muted tiny" id="exam-paper-count">0 份</span></div>
            <div class="paper-create-row">
              <label class="search-field"><span>题量</span><select id="paper-count"><option value="8">8 题</option><option value="10" selected>10 题</option><option value="12">12 题</option><option value="15">15 题</option></select></label>
              <label class="search-field"><span>限时</span><select id="paper-minutes"><option value="30">30 分钟</option><option value="45" selected>45 分钟</option><option value="60">60 分钟</option><option value="90">90 分钟</option></select></label>
              <button class="btn small primary" type="button" id="paper-create">生成一份模拟卷</button>
            </div>
            <div id="paper-list" class="stack"></div>
          </section>
        </div>
      </section>

      <section class="view" id="view-paper" aria-label="模拟卷">
        <div class="paper-top">
          <button class="btn small ghost" type="button" id="paper-back">← 返回备考</button>
          <div class="paper-heading"><p class="eyebrow accent" id="paper-kicker">模拟卷</p><h2 id="paper-title">模拟卷</h2><p class="muted tiny" id="paper-meta"></p></div>
          <div class="paper-timer" id="paper-timer" aria-live="off">--:--</div>
        </div>
        <div class="paper-progress-track"><div class="paper-progress-fill" id="paper-progress-fill" style="width:0%"></div></div>
        <div id="paper-body" class="paper-body"></div>
        <div class="paper-footer" id="paper-footer"></div>
      </section>

      <section class="view" id="view-about" aria-label="关于">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">关于</p><h2>AI 教师黑板</h2><p>开窍 Aha Tutor 的 Syntropy 插件版本，把课程设计、白板课堂和主动复习放到一个本地工作台里。</p></div></div>
        <div class="about-layout">
          <section class="panel about-card">
            <div class="about-brand"><span class="about-logo">🎓</span><div><strong>AI 教师黑板</strong><small>开窍 · AI 私人老师</small></div></div>
            <p class="muted">交互方式与视觉风格对齐开源项目 <a href="https://github.com/BaronCyrus/dsh-aha-tutor" target="_blank" rel="noopener noreferrer">BaronCyrus/dsh-aha-tutor</a>（MIT License）。由 Syntropy 官方维护为 V2 插件。</p>
            <div class="about-meta"><span>版本</span><strong id="about-version">0.5.0</strong></div>
            <div class="about-meta"><span>数据存储</span><strong id="about-storage">本机 SQLite · schema 9</strong></div>
            <div class="about-meta"><span>模型能力</span><strong>宿主 agent.chat（真实模型）</strong></div>
            <div class="about-meta"><span>公式渲染</span><strong>KaTeX 0.16 离线打包</strong></div>
          </section>
          <section class="panel about-card">
            <h3>隐私与本地优先</h3>
            <ul class="about-list">
              <li>课程蓝图、课堂进度、练习、闪卡、资料、画像与模拟卷都保存在插件自己的 SQLite 数据库中。</li>
              <li>只有你触发生成、答疑或讲解时，才会通过宿主网关调用模型；不会把数据写进其他任务。</li>
              <li>讲课旁支、错题和模拟卷答案都由插件持久化，刷新后可以恢复。</li>
              <li>不包含远程遥测，字体与 KaTeX 均离线随插件分发。</li>
            </ul>
            <h3>来源与致谢</h3>
            <p class="muted small">感谢 <a href="https://github.com/BaronCyrus/dsh-aha-tutor" target="_blank" rel="noopener noreferrer">dsh-aha-tutor</a> 作者 BaronCyrus 及社区，原项目采用 MIT License。板书使用 Caveat 与 LXGW WenKai GB 开源字体（OFL）。</p>
          </section>
          <section class="panel about-card">
            <h3>这个插件能做什么</h3>
            <ul class="about-list">
              <li><b>定制课程</b>：先访谈再生成蓝图，可确认开课、按讲准备白板课。</li>
              <li><b>白板课堂</b>：步骤播放、语音、字幕、随堂检查、举手提问、换讲法与纠错旁支。</li>
              <li><b>主动复习</b>：单元测验、闪卡、错题本、知识点掌握度。</li>
              <li><b>资料与工具</b>：资料库消化、速查表、笔记、讲解短片、两分钟白板。</li>
              <li><b>备考</b>：学习计划、考试要求与限时模拟卷，交卷后逐题解析。</li>
            </ul>
          </section>
        </div>
      </section>

      <section class="view" id="view-settings" aria-label="设置">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">设置</p><h2>学习体验</h2><p>这些偏好保存在插件自己的数据库里，换设备前也会跟随数据目录。</p></div></div>
        <div class="settings-grid">
          <section class="panel"><h3>文字大小</h3><p class="muted tiny">调整全站阅读大小，不影响白板板书字号。</p><div class="setting-options" id="setting-text"><button class="chip-button active" type="button" data-text-size="normal">标准</button><button class="chip-button" type="button" data-text-size="large">大号</button><button class="chip-button" type="button" data-text-size="larger">特大</button></div></section>
          <section class="panel"><h3>语音</h3><div class="setting-row"><span>讲解引擎</span><div class="setting-options" id="setting-voice-engine"><button class="chip-button" type="button" data-voice-engine="browser">浏览器语音</button><button class="chip-button" type="button" data-voice-engine="off">关闭</button></div></div><label class="setting-slider"><span>语速 <strong id="setting-voice-rate-value">1.0×</strong></span><input id="setting-voice-rate" type="range" min="0.5" max="2" step="0.05" value="1"></label><button class="btn small" type="button" id="setting-voice-test">🔊 试听一句</button></section>
          <section class="panel"><h3>白板</h3><div class="setting-row"><span>板书主题</span><div class="setting-options" id="setting-theme"><button class="chip-button active" type="button" data-board-theme="auto">跟随系统</button><button class="chip-button" type="button" data-board-theme="light">浅色纸张</button><button class="chip-button" type="button" data-board-theme="dark">深色粉笔</button></div></div><div class="setting-row"><span>板书字体</span><div class="setting-options" id="setting-board-font"><button class="chip-button active" type="button" data-board-font="hand">手写体</button><button class="chip-button" type="button" data-board-font="standard">标准体</button></div></div><div class="setting-row"><span>白板视图</span><div class="setting-options" id="setting-board-view"><button class="chip-button active" type="button" data-board-view="canvas">连续画布</button><button class="chip-button" type="button" data-board-view="pages">分页</button></div></div></section>
          <section class="panel"><h3>课堂</h3><div class="setting-row"><span>打开讲次后自动播放</span><button class="chip-button active" type="button" id="setting-autoplay">开启</button></div><div class="setting-row"><span>默认显示字幕</span><button class="chip-button active" type="button" id="setting-captions">开启</button></div><div class="setting-row"><span>快捷键</span><span class="muted tiny">空格 播放/暂停 · ←/→ 步进 · V 朗读当前步</span></div></section>
          <section class="panel"><h3>数据</h3><div class="setting-row"><span>本地保存</span><strong id="setting-storage">SQLite 插件数据库</strong></div><div class="setting-row"><span>插件版本</span><strong id="setting-version">0.5.0</strong></div></section>
        </div>
      </section>

      <section class="practice-runner" id="practice-runner" hidden aria-live="polite">
        <div class="runner-card" id="practice-runner-card"></div>
      </section>
    </div>
  </main>
</div>
<div class="toast" id="toast" role="alert"></div>`;
