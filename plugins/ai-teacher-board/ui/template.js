export const template = String.raw`<div class="app">
  <aside class="sidebar" aria-label="AI 教师黑板导航">
    <button class="brand" type="button" data-view="home" aria-label="返回首页">
      <span class="brand-icon" aria-hidden="true">✦</span>
      <span class="brand-copy"><strong>AI 教师黑板</strong><small>私人学习工作台</small></span>
    </button>
    <nav class="main-nav">
      <button class="nav-item active" type="button" data-view="home"><span class="nav-icon">⌂</span><span>首页</span></button>
      <button class="nav-item" type="button" data-view="courses"><span class="nav-icon">▤</span><span>我的课程</span></button>
      <button class="nav-item" type="button" data-view="practice"><span class="nav-icon">◎</span><span>练习与复习</span></button>
      <button class="nav-item" type="button" data-view="plan"><span class="nav-icon">▦</span><span>学习计划</span></button>
      <button class="nav-item" type="button" data-view="library"><span class="nav-icon">▥</span><span>资料</span></button>
      <button class="nav-item" type="button" data-view="profile"><span class="nav-icon">◉</span><span>我的画像</span></button>
      <button class="nav-item" type="button" data-view="chat"><span class="nav-icon">✦</span><span>和老师对话</span></button>
    </nav>
    <div class="sidebar-note">
      <span>本机持久保存</span>
      <strong id="sidebar-lessons">0 课</strong>
      <button class="link-button" type="button" data-view="classroom">回到课堂</button>
    </div>
  </aside>

  <main class="workspace">
    <header class="topbar">
      <div class="topbar-copy">
        <p class="eyebrow" id="top-eyebrow">学习工作台</p>
        <h1 id="top-title">今天想弄懂什么？</h1>
      </div>
      <div class="topbar-actions">
        <button class="btn ghost small" id="refresh">刷新</button>
        <button class="btn small" id="top-export" hidden>导出讲义</button>
      </div>
    </header>

    <div class="content">
      <section class="view active home-view" id="view-home" aria-label="首页">
        <section class="hero-card">
          <div class="hero-heading">
            <div>
              <p class="eyebrow accent">私人老师</p>
              <h2>今天想弄懂什么？</h2>
              <p>说出你想学的内容，或者附上教材。老师会先了解你，再沿着课程、板书、练习和复习一步一步讲清楚。</p>
            </div>
            <span class="hero-mark" aria-hidden="true">✎</span>
          </div>
          <div class="composer">
            <textarea id="home-goal" rows="4" placeholder="例如：三周内搞懂线性代数里的特征值，最好能结合图形直观理解"></textarea>
            <div class="composer-foot">
              <div class="composer-tools">
                <button class="btn small ghost" type="button" id="add-materials">＋ 添加资料</button>
                <button class="btn small ghost research-button" type="button" id="research-materials" aria-pressed="false">⌕ 联网查资料</button>
                <input id="home-files" type="file" hidden multiple>
                <span class="attachment-note" id="attachment-note">文本资料会随学习需求一起交给老师</span>
              </div>
              <div class="composer-actions">
                <button class="text-action" type="button" id="home-skip">跳过提问，直接交给老师</button>
                <button class="btn primary" type="button" id="home-submit">开始</button>
              </div>
            </div>
          </div>
          <div class="mode-row" id="home-modes">
            <button class="mode active" type="button" data-mode="course"><span>✦</span>定制一门课</button>
            <button class="mode" type="button" data-mode="explain"><span>◌</span>讲个概念</button>
            <button class="mode" type="button" data-mode="solve"><span>∑</span>陪我解题</button>
            <button class="mode" type="button" data-mode="visualize"><span>▱</span>画出来看看</button>
            <button class="mode" type="button" data-mode="digest"><span>▤</span>消化长文档</button>
            <button class="mode" type="button" data-mode="short"><span>◫</span>两分钟短片</button>
          </div>
          <div class="handoff-note" id="handoff-note" hidden></div>
        </section>

        <section class="section-block">
          <div class="section-heading">
            <div><h2>继续学习</h2><p>从上次停下的位置接着来</p></div>
            <button class="link-button" type="button" data-view="courses">全部课程 →</button>
          </div>
          <div class="continue-grid" id="continue-grid"></div>
        </section>

        <section class="section-block">
          <div class="section-heading">
            <div><h2>今天的安排</h2><p>按课程节奏、到期复习和薄弱点生成</p></div>
            <button class="link-button" type="button" data-view="plan">学习计划 →</button>
          </div>
          <div class="schedule-list" id="today-list"></div>
        </section>

        <section class="section-block">
          <div class="section-heading">
            <div><h2>示例课程</h2><p>先体验一条完整学习路径，再让老师按你的目标定制。</p></div>
          </div>
          <div class="sample-grid" id="sample-grid"></div>
        </section>

        <section class="section-block" id="pending-section" hidden>
          <div class="section-heading"><div><h2>等待老师处理</h2><p>已同步到插件内的老师对话，可直接发给模型继续处理</p></div></div>
          <div class="request-list" id="pending-list"></div>
        </section>
      </section>
      <section class="view" id="view-courses" aria-label="我的课程">
        <div class="section-heading page-heading">
          <div><p class="eyebrow accent">学习库</p><h2>我的课程</h2><p>课程蓝图、讲次进度和已生成的课堂会合并展示。</p></div>
          <label class="search-field"><span>搜索</span><input id="course-search" type="search" placeholder="课程、单元或知识点"></label>
        </div>
        <div class="course-grid" id="course-grid"></div>
      </section>

      <section class="view" id="view-course" aria-label="课程详情">
        <div class="course-detail-head" id="course-detail-head"></div>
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
          <div><p class="eyebrow accent">主动回忆</p><h2>练习与复习</h2><p>先做到期闪卡和错题，再从课程练习集巩固新的知识点。</p></div>
          <button class="btn small" type="button" id="review-mistakes">开始复习</button>
        </div>
        <div class="practice-overview">
          <section class="metric-card"><span>到期闪卡</span><strong id="due-card-count">0</strong><small>按间隔重复安排</small></section>
          <section class="metric-card"><span>待回练错题</span><strong id="due-mistake-count">0</strong><small>第二天起再次练习</small></section>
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
        <div class="section-heading page-heading"><div><p class="eyebrow accent">节奏</p><h2>学习计划</h2><p>以课程设置、未完成讲次和到期复习为基础自动排程。</p></div><button class="btn small ghost" id="plan-refresh">重新排程</button></div>
        <div class="plan-summary" id="plan-summary"></div>
        <div class="plan-days" id="plan-days"></div>
      </section>

      <section class="view" id="view-library" aria-label="资料">
        <div class="section-heading page-heading"><div><p class="eyebrow accent">参考来源</p><h2>资料</h2><p>课程资料和讲次中引用的来源集中在这里。</p></div></div>
        <div class="library-grid" id="library-list"></div>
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
          <div><p class="eyebrow accent">插件自有对话</p><h2>和老师聊聊</h2><p>这里的消息只保存在本插件的数据库里，由插件自己的处理器转发给模型，不进入任务的对话区。</p></div>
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
              <div class="caption-bar" id="caption-bar" aria-live="polite">打开一门课，老师会在这里边讲边写。</div>
              <div class="board-controls">
                <button class="control" id="prev-step" title="上一步" aria-label="上一步">‹</button>
                <button class="control play" id="play-step">▶ 开讲</button>
                <button class="control" id="next-step" title="下一步" aria-label="下一步">›</button>
                <span class="stepprint" id="step-print">0 / 0</span>
                <select class="speed" id="speed" aria-label="讲解速度"><option value="0.85">0.85×</option><option value="1" selected>1×</option><option value="1.25">1.25×</option><option value="1.5">1.5×</option></select>
                <button class="control" id="replay" title="重播本步板书" aria-label="重播本步板书">↻</button>
              </div>
            </section>
            <div id="check-slot"></div>
          </div>
          <aside class="classroom-side">
            <section class="panel">
              <div class="panel-heading"><h3>课堂目标</h3><small id="goal-count">0/0</small></div>
              <ul class="goals" id="goal-list"><li class="goal"><span class="goal-index">1</span><span>等待课程载入</span></li></ul>
              <div class="progress-track"><div class="progress-fill" id="progress-fill" style="width:0%"></div></div>
              <div class="progress-meta"><span id="progress-label">0%</span><span id="progress-detail">尚未开始</span></div>
            </section>
            <section class="panel">
              <div class="panel-heading"><h3>讲解记录</h3><small id="transcript-count">0 步</small></div>
              <div class="transcript" id="transcript"><p class="muted tiny">课堂开始后，可在这里跳回任意一步。</p></div>
            </section>
            <section class="panel ask-panel">
              <div class="panel-heading"><h3>有问题就问</h3><span class="muted tiny">交给老师</span></div>
              <div class="quick-actions">
                <button class="chip-button" type="button" data-request-kind="question">举手提问</button>
                <button class="chip-button" type="button" data-request-kind="reexplain">换个讲法</button>
                <button class="chip-button" type="button" data-request-kind="correction">这一步不对？</button>
              </div>
              <textarea id="classroom-question" rows="3" placeholder="写下你的问题，或选择一种讲解方式"></textarea>
              <div class="composer-actions"><span class="muted tiny" id="request-kind-label">举手提问</span><button class="btn small primary" type="button" id="send-classroom-request">交给老师</button></div>
            </section>
            <section class="panel"><div class="inline-stat"><div class="stat"><strong id="stat-due">0</strong><span>待回练错题</span></div><div class="stat"><strong id="stat-pending">0</strong><span>待老师复核</span></div></div></section>
          </aside>
        </div>
      </section>

      <section class="practice-runner" id="practice-runner" hidden aria-live="polite">
        <div class="runner-card" id="practice-runner-card"></div>
      </section>
    </div>
  </main>
</div>
<div class="toast" id="toast" role="alert"></div>`;
