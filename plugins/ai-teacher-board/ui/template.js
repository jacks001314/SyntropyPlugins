export const template = String.raw`<div class="app">
    <nav class="rail" aria-label="教师黑板主导航">
      <div class="brand-mark" aria-hidden="true">✎</div>
      <div class="brand-word">AI TEACHER BOARD</div>
      <div class="rail-nav">
        <button class="rail-button active" data-view="classroom" title="课堂" aria-pressed="true">▤<span>课堂</span></button>
        <button class="rail-button" data-view="library" title="课程库" aria-pressed="false">▥<span>课程库</span></button>
        <button class="rail-button" data-view="progress" title="学习进度" aria-pressed="false">◔<span>进度</span></button>
      </div>
      <div class="rail-spacer"></div>
      <div class="keep-note">本机保存<br><span id="rail-lessons">0 课</span></div>
    </nav>
    <main class="main">
      <header class="topbar">
        <div class="crumbs">
          <p class="eyebrow" id="top-course">个人课堂</p>
          <h1 class="top-title" id="top-title">AI 教师黑板</h1>
        </div>
        <div class="top-actions">
          <button class="btn small ghost" id="refresh">刷新</button>
          <button class="btn small export" id="export">导出讲义</button>
        </div>
      </header>
      <div class="content">
        <section class="view active" id="view-classroom" aria-label="课堂">
          <div class="classroom-layout">
            <div class="stage">
              <div class="board-shell">
                <div class="chalk-line"></div>
                <div class="board-head">
                  <div><p class="board-kicker" id="board-kicker">准备上课</p><h2 class="board-title" id="board-title">让一个知识点真正讲清楚</h2></div>
                  <span class="board-step-chip" id="board-step-chip">未开始</span>
                </div>
                <div class="board-body" id="board-body"></div>
                <div class="caption-bar" id="caption-bar" aria-live="polite">打开一门课，老师会在这里边讲边写。</div>
                <div class="board-controls">
                  <button class="control" id="prev-step" title="上一步" aria-label="上一步">↶</button>
                  <button class="control play" id="play-step">▶ 开讲</button>
                  <button class="control" id="next-step" title="下一步" aria-label="下一步">↷</button>
                  <span class="stepprint" id="step-print">0 / 0</span>
                  <select class="speed" id="speed" aria-label="讲解速度"><option value="0.85">0.85×</option><option value="1" selected>1×</option><option value="1.25">1.25×</option><option value="1.5">1.5×</option></select>
                  <button class="control" id="replay" title="重播本步板书" aria-label="重播本步板书">↺</button>
                </div>
              </div>
              <div id="check-slot"></div>
            </div>
            <aside class="side-panel">
              <section class="card card-pad">
                <h2 class="card-title">课堂目标 <small id="goal-count">0/0</small></h2>
                <ul class="goals" id="goal-list"><li class="goal"><span class="goal-index">1</span><span>等待课程载入</span></li></ul>
                <div style="margin-top:15px"><div class="progress-track"><div class="progress-fill" id="progress-fill" style="width:0%"></div></div><div class="progress-meta"><span id="progress-label">0%</span><span id="progress-detail">尚未开始</span></div></div>
              </section>
              <section class="card card-pad">
                <h2 class="card-title">讲解记录 <small id="transcript-count">0 步</small></h2>
                <div class="transcript" id="transcript"><p class="muted tiny">课堂开始后，可在这里跳回任意一步。</p></div>
              </section>
              <section class="card card-pad">
                <h2 class="card-title">学习状态</h2>
                <div class="inline-stat"><div class="stat"><strong id="stat-due">0</strong><span>待回练错题</span></div><div class="stat"><strong id="stat-pending">0</strong><span>待老师复核</span></div></div>
                <button class="btn small ghost" id="open-progress" style="margin-top:10px;padding-left:0">查看知识点与错题 →</button>
              </section>
            </aside>
          </div>
        </section>
        <section class="view" id="view-library" aria-label="课程库">
          <div class="section-head"><div><h2 class="page-title">课程库</h2><p class="page-subtitle">Agent 写入的结构化课程保存在本机插件数据库中。</p></div><div class="toolbar"><input class="search" id="lesson-search" aria-label="搜索课程、单元或标签" placeholder="搜索课程、单元或标签"><button class="btn small" id="library-sample">载入示例课</button></div></div>
          <div id="library-content"></div>
        </section>
        <section class="view" id="view-progress" aria-label="学习进度">
          <div class="section-head"><div><h2 class="page-title">学习进度</h2><p class="page-subtitle">根据答题正确率、置信度和提示使用情况估计掌握程度。</p></div><button class="btn small" id="review-due">开始错题回练</button></div>
          <div class="progress-layout">
            <section class="card card-pad"><h2 class="card-title">知识点掌握 <small id="mastery-count">0 个</small></h2><div class="list" id="mastery-list"><p class="muted tiny">完成随堂检查后，这里会出现知识点雷达。</p></div></section>
            <section class="card card-pad"><h2 class="card-title">错题本 <small id="mistake-count">0 道</small></h2><div class="list" id="mistake-list"><p class="muted tiny">目前没有错题。</p></div></section>
          </div>
        </section>
      </div>
    </main>
  </div>
  <div class="toast" id="toast" role="alert"></div>`;
