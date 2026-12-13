import { template } from './template.js'

export function mount(context) {
  const { root, call: hostCall, signal } = context
  const $ = (selector) => root.querySelector(selector)
  const $all = (selector) => root.querySelectorAll(selector)

  const state = {
    view: 'classroom', status: null, lessons: [], mastery: [], recommendation: 'continue', mistakes: [],
    session: null, choice: null, confidence: 'unsure', hintsUsed: 0, hintsShown: 0, checkKey: '',
    playing: false, revealedOps: Number.POSITIVE_INFINITY, refreshToken: 0,
  }
  let playbackTimer = null
  let playbackFinishTimer = null
  let toastTimer = null

  function newId(prefix) {
    const random = globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random().toString(36).slice(2)}`
    return `${prefix}-${random}`
  }

  function call(method, params = {}) {
    if (signal.aborted) {
      return Promise.reject(new DOMException('插件界面已关闭', 'AbortError'))
    }
    return new Promise((resolve, reject) => {
      let settled = false
      const abort = () => {
        if (settled) return
        settled = true
        reject(new DOMException('插件界面已关闭', 'AbortError'))
      }
      signal.addEventListener('abort', abort, { once: true })
      hostCall(method, params).then((value) => {
        if (settled) return
        settled = true
        signal.removeEventListener('abort', abort)
        resolve(value)
      }, (error) => {
        if (settled) return
        settled = true
        signal.removeEventListener('abort', abort)
        reject(error)
      })
    })
  }

  function node(tag, className, text) {
    const element = document.createElement(tag)
    if (className) element.className = className
    if (text !== undefined) element.textContent = String(text)
    return element
  }

  function clear(element) {
    while (element.firstChild) element.removeChild(element.firstChild)
  }

  function appendTextWithBreaks(parent, value) {
    String(value ?? '').split('\n').forEach((line, index) => {
      if (index > 0) parent.appendChild(document.createElement('br'))
      parent.appendChild(document.createTextNode(line))
    })
  }

  function appendRich(parent, value) {
    const text = String(value ?? '')
    const pattern = /(\*\*[^*]+\*\*|`[^`]+`|\$[^$\n]+\$)/g
    let cursor = 0
    for (const match of text.matchAll(pattern)) {
      if (match.index > cursor) appendTextWithBreaks(parent, text.slice(cursor, match.index))
      const token = match[0]
      if (token.startsWith('**')) {
        const strong = document.createElement('strong')
        appendTextWithBreaks(strong, token.slice(2, -2))
        parent.appendChild(strong)
      } else if (token.startsWith('$')) {
        const math = node('span', 'inline-math')
        appendFormula(math, token.slice(1, -1))
        parent.appendChild(math)
      } else {
        parent.appendChild(node('code', '', token.slice(1, -1)))
      }
      cursor = match.index + token.length
    }
    if (cursor < text.length) appendTextWithBreaks(parent, text.slice(cursor))
  }

  function appendFormula(parent, value) {
    let text = String(value ?? '')
      .replace(/\\text\{([^}]*)\}/g, '$1')
      .replace(/\\sqrt\{([^}]*)\}/g, '√$1')
      .replace(/\\frac\{([^}]*)\}\{([^}]*)\}/g, '($1)/($2)')
      .replace(/\\mid/g, ' | ')
      .replace(/\\cdot/g, ' · ')
      .replace(/\\times/g, ' × ')
      .replace(/\\left|\\right/g, '')
      .replace(/\$/g, '')
    const superscript = /(\^\{[^}]+\}|\^[-+]?\d+)/g
    let cursor = 0
    for (const match of text.matchAll(superscript)) {
      if (match.index > cursor) parent.appendChild(document.createTextNode(text.slice(cursor, match.index)))
      const exponent = node('sup', '', match[0].startsWith('^{') ? match[0].slice(2, -1) : match[0].slice(1))
      parent.appendChild(exponent)
      cursor = match.index + match[0].length
    }
    if (cursor < text.length) parent.appendChild(document.createTextNode(text.slice(cursor)))
  }

  function showToast(message) {
    const toast = $('#toast')
    if (!toast) return
    toast.textContent = String(message || '发生错误')
    toast.classList.add('show')
    clearTimeout(toastTimer)
    toastTimer = setTimeout(() => toast.classList.remove('show'), 5200)
  }

  async function withBusy(button, work) {
    if (button) button.disabled = true
    try {
      return await work()
    } catch (error) {
      if (!signal.aborted) showToast(error.message)
      return undefined
    } finally {
      if (button && button.isConnected) {
        button.disabled = false
        syncNavigationButtons()
      }
    }
  }

  function syncNavigationButtons() {
    const next = $('#next-step')
    const prev = $('#prev-step')
    const play = $('#play-step')
    if (!next || !prev || !play) return
    if (!state.session) {
      next.disabled = true
      prev.disabled = true
      play.disabled = true
      return
    }
    const completed = state.session.session.state === 'completed'
    const currentIndex = state.session.session.currentIndex || 0
    const total = state.session.totalSteps || 0
    next.disabled = completed || !state.session.canAdvance
    prev.disabled = completed ? total === 0 : currentIndex <= 0
    play.disabled = completed || !state.session.currentStep
    const replay = $('#replay')
    if (replay) replay.disabled = completed || !state.session.currentStep
  }

  function switchView(view) {
    if (view !== 'classroom' && state.playing) stopPlayback()
    state.view = view
    $all('.rail-button').forEach((button) => button.classList.toggle('active', button.dataset.view === view))
    $all('.view').forEach((section) => section.classList.toggle('active', section.id === `view-${view}`))
    if (view === 'library') renderLibrary()
    if (view === 'progress') renderProgress()
    updateTopbar()
  }

  function updateTopbar() {
    if (state.session && state.view === 'classroom') {
      const lesson = state.session.lesson
      $('#top-course').textContent = lesson.courseTitle || lesson.unitTitle || '个人课堂'
      $('#top-title').textContent = lesson.title || 'AI 教师黑板'
    } else if (state.view === 'library') {
      $('#top-course').textContent = '课程资料'
      $('#top-title').textContent = '选择课程或继续上次进度'
    } else if (state.view === 'progress') {
      $('#top-course').textContent = '学习复盘'
      $('#top-title').textContent = '掌握度、错题与下一步'
    } else {
      $('#top-course').textContent = '个人课堂'
      $('#top-title').textContent = state.session?.lesson?.title || 'AI 教师黑板'
    }
    $('#export').disabled = !state.session?.session?.lessonId
  }

  async function refreshAll() {
    const token = ++state.refreshToken
    const calls = [
      call('teacher.status'), call('teacher.lesson_list', {}), call('teacher.mastery_list', {}),
      call('teacher.mistakes_list', { includeResolved: true, limit: 100 }), call('teacher.session_current', {}),
    ]
    const results = await Promise.allSettled(calls)
    if (signal.aborted || token !== state.refreshToken) return
    const failures = []
    results.forEach((result, index) => {
      if (result.status !== 'fulfilled') {
        failures.push(result.reason)
        return
      }
      if (index === 0) state.status = result.value
      if (index === 1) state.lessons = result.value.lessons || []
      if (index === 2) {
        state.mastery = result.value.concepts || []
        state.recommendation = result.value.recommendation || 'continue'
      }
      if (index === 3) state.mistakes = result.value.mistakes || []
      if (index === 4) state.session = result.value.session || null
    })
    renderAll()
    if (failures.length) showToast(failures[0].message)
  }

  function renderAll() {
    renderStatus()
    renderBoard()
    renderLibrary()
    renderProgress()
    updateTopbar()
  }

  function renderStatus() {
    const stats = state.status?.stats || {}
    $('#rail-lessons').textContent = `${stats.lessons ?? state.lessons.length} 课`
    $('#stat-due').textContent = String(stats.openMistakes ?? state.mistakes.filter((item) => !item.resolvedAt).length)
    $('#stat-pending').textContent = String(stats.pendingReviews ?? 0)
  }

  function updateSessionStatsFromView(view) {
    if (!state.status) return
    const base = state.status.stats || {}
    state.status.stats = { ...base, pendingReviews: view?.pendingReviews ?? base.pendingReviews ?? 0 }
    renderStatus()
  }

  function lessonConcepts(lesson) {
    const result = []
    const seen = new Set()
    for (const concept of lesson?.concepts || []) {
      if (!concept?.id || seen.has(concept.id)) continue
      seen.add(concept.id)
      result.push(concept)
    }
    return result
  }

  function currentGoalIndex(session) {
    const current = session?.currentStep
    if (!current) return (session?.lesson?.objectives || []).length
    return Math.max(0, Number(current.goal) || 0)
  }

  function stepOperations(step) {
    return Array.isArray(step?.ops) ? step.ops : []
  }

  function renderBoard() {
    const board = $('#board-body')
    const goals = $('#goal-list')
    clear(board)
    clear(goals)
    const session = state.session
    const next = $('#next-step')
    const prev = $('#prev-step')
    const play = $('#play-step')
    if (!session) {
      renderEmptyBoard(board)
      next.disabled = true
      prev.disabled = true
      play.disabled = true
      $('#replay').disabled = true
      $('#check-slot').replaceChildren()
      return
    }
    const lesson = session.lesson
    const total = session.totalSteps || lesson.steps?.length || 0
    const currentIndex = session.session.currentIndex || 0
    const completed = session.session.state === 'completed'
    const step = completed ? null : session.currentStep
    $('#board-kicker').textContent = step?.aside ? `${asideLabel(step.aside.kind)} · 回答问题` : (lesson.unitTitle || lesson.courseTitle || 'AI 教师黑板')
    $('#board-title').textContent = completed ? `${lesson.title} · 完成` : (step?.title || lesson.title)
    $('#board-step-chip').textContent = completed ? `${total} / ${total}` : `${Math.min(currentIndex + 1, total)} / ${total}`
    $('#step-print').textContent = completed ? `${total} / ${total}` : `${Math.min(currentIndex + 1, total)} / ${total}`
    $('#caption-bar').textContent = completed ? '这节课的板书已经讲完，可以导出讲义或回看任意一步。' : (step?.say || '老师正在准备板书。')
    $('#progress-fill').style.width = `${completed ? 100 : session.progressPercent || 0}%`
    $('#progress-label').textContent = `${completed ? 100 : session.progressPercent || 0}%`
    $('#progress-detail').textContent = completed ? '已完成' : `第 ${Math.min(currentIndex + 1, total)} 步`
    $('#transcript-count').textContent = `${total} 步`
    next.textContent = completed ? '已完成' : currentIndex + 1 >= total ? '完成课堂' : '下一步'
    next.title = !session.canAdvance ? '先完成当前随堂检查' : ''
    syncNavigationButtons()
    if (completed) {
      board.appendChild(renderCompletion(session))
    } else if (step) {
      if (step.aside) board.appendChild(node('span', 'aside-badge', `${asideLabel(step.aside.kind)} · 延伸讲解`))
      const ops = stepOperations(step)
      const visible = Number.isFinite(state.revealedOps) ? ops.slice(0, state.revealedOps) : ops
      for (const op of visible) board.appendChild(renderOp(op))
      if (!visible.length) {
        const box = node('div', 'board-empty')
        box.appendChild(node('strong', '', state.playing ? '老师正在讲解…' : '这一页没有板书'))
        box.appendChild(node('p', '', state.playing ? '本步骤只有讲解文本。' : '本步骤只有讲解文本，按「开讲」播放，或直接点「下一步」。'))
        board.appendChild(box)
      }
    }
    renderGoals(lesson, session)
    renderTranscript(session)
    renderCheck(session)
    updateSessionStatsFromView(session)
    updatePlayButton()
  }

  function renderEmptyBoard(board) {
    $('#board-kicker').textContent = '准备上课'
    $('#board-title').textContent = '让一个知识点真正讲清楚'
    $('#board-step-chip').textContent = '未开始'
    $('#caption-bar').textContent = '打开一门课，老师会在这里边讲边写。'
    $('#step-print').textContent = '0 / 0'
    $('#progress-fill').style.width = '0%'
    $('#progress-label').textContent = '0%'
    $('#progress-detail').textContent = '尚未开始'
    $('#goal-count').textContent = '0/0'
    $('#transcript-count').textContent = '0 步'
    $('#transcript').replaceChildren(node('p', 'muted tiny', '课堂开始后，可在这里跳回任意一步。'))
    const empty = node('div', 'board-empty')
    const inner = node('div')
    inner.appendChild(node('strong', '', state.lessons.length ? '从课程库继续学习' : '先准备第一堂课'))
    inner.appendChild(node('p', '', state.lessons.length ? '选择一门课，课堂进度会自动恢复。' : '载入示例课，或让 Agent 用 teacher.lesson_create 写入课程。'))
    const actions = node('div', 'toolbar')
    actions.style.justifyContent = 'center'
    const library = node('button', 'btn small', '打开课程库')
    library.addEventListener('click', () => switchView('library'))
    const sample = node('button', 'btn small primary', '载入示例课')
    sample.addEventListener('click', () => withBusy(sample, loadSample))
    actions.append(library, sample)
    inner.appendChild(actions)
    empty.appendChild(inner)
    board.appendChild(empty)
  }
  function renderCompletion(session) {
    const answers = session.answers || []
    const correct = answers.filter((answer) => answer.correct && !answer.needsReview).length
    const pending = answers.filter((answer) => answer.needsReview).length
    const box = node('div', 'board-empty')
    const inner = node('div')
    inner.appendChild(node('strong', '', '这节课讲完了'))
    inner.appendChild(node('p', '', `已记录 ${answers.length} 次作答，其中 ${correct} 次已判定正确${pending ? `，${pending} 次等待老师复核` : ''}。`))
    const actions = node('div', 'toolbar')
    actions.style.justifyContent = 'center'
    const library = node('button', 'btn small', '回到课程库')
    library.addEventListener('click', () => switchView('library'))
    const progress = node('button', 'btn small primary', '查看掌握度与错题')
    progress.addEventListener('click', () => switchView('progress'))
    actions.append(library, progress)
    inner.appendChild(actions)
    box.appendChild(inner)
    return box
  }

  function renderGoals(lesson, session) {
    const goals = lesson.objectives?.length ? lesson.objectives : lessonConcepts(lesson).map((concept) => concept.label)
    const currentGoal = currentGoalIndex(session)
    $('#goal-count').textContent = `${Math.min(currentGoal, goals.length)}/${goals.length}`
    const container = $('#goal-list')
    if (!goals.length) {
      container.appendChild(node('li', 'goal', '本课没有单独列出目标，课堂内容会按步骤推进。'))
      return
    }
    goals.forEach((goal, index) => {
      const item = node('li', 'goal')
      const mark = node('span', 'goal-index', index < currentGoal ? '✓' : String(index + 1))
      if (index < currentGoal) mark.style.borderColor = 'var(--teal)'
      item.append(mark, node('span', '', goal))
      container.appendChild(item)
    })
  }

  function renderTranscript(session) {
    const container = $('#transcript')
    clear(container)
    const steps = session.lesson.steps || []
    const current = session.session.currentIndex
    const visibleThrough = session.session.state === 'completed' ? steps.length - 1 : current
    for (let index = 0; index <= visibleThrough; index += 1) {
      const step = steps[index]
      if (!step) continue
      const line = node('button', 'transcript-line', `${index + 1}. ${step.aside ? '↳ ' : ''}${step.title || clip(step.say, 42)}`)
      line.classList.toggle('current', index === current && session.session.state !== 'completed')
      line.addEventListener('click', () => withBusy(line, () => seekTo(index)))
      container.appendChild(line)
    }
    if (!container.firstChild) container.appendChild(node('p', 'muted tiny', '课堂开始后，可在这里跳回任意一步。'))
  }

  function renderCheck(session) {
    const slot = $('#check-slot')
    clear(slot)
    if (!session || session.session.state === 'completed') return
    const check = session.currentStep?.check
    if (!check) return
    const attempts = (session.answers || []).filter((answer) => answer.checkId === check.id)
    const latest = attempts[attempts.length - 1]
    const checkKey = `${session.session.id}:${check.id}`
    if (state.checkKey !== checkKey) {
      state.checkKey = checkKey
      state.choice = null
      state.confidence = 'unsure'
      state.hintsUsed = 0
      state.hintsShown = 0
    }
    const card = node('section', 'check-card')
    const head = node('div', 'check-head')
    const icon = node('div', 'check-icon', '?')
    const promptBlock = node('div', 'check-prompt')
    promptBlock.appendChild(node('p', 'check-title', `随堂检查 · ${checkKind(check.kind)}`))
    const prompt = node('p')
    appendRich(prompt, check.prompt)
    promptBlock.appendChild(prompt)
    head.append(icon, promptBlock)
    const body = node('div', 'check-body')
    card.append(head, body)
    if (latest) {
      const feedback = node('div', `check-feedback${latest.correct || latest.needsReview ? '' : ' wrong'}`, latest.feedback || (latest.needsReview ? '已保存，等待老师复核。' : '已记录。'))
      feedback.setAttribute('role', 'status')
      body.appendChild(feedback)
      if (latest.needsReview || latest.correct) {
        slot.appendChild(card)
        return
      }
    }
    const form = node('div')
    if (check.kind === 'choice') {
      const grid = node('div', 'choice-grid')
      ;(check.options || []).forEach((option, index) => {
        const choice = node('button', 'choice')
        choice.type = 'button'
        choice.dataset.index = String(index)
        choice.classList.toggle('selected', state.choice === index)
        choice.append(node('span', 'choice-key', String.fromCharCode(65 + index)), node('span', '', option))
        choice.addEventListener('click', () => {
          state.choice = index
          grid.querySelectorAll('.choice').forEach((item) => item.classList.toggle('selected', Number(item.dataset.index) === index))
        })
        grid.appendChild(choice)
      })
      form.appendChild(grid)
    } else {
      const input = node(check.kind === 'number' || check.kind === 'blank' ? 'input' : 'textarea', `answer-input${check.kind === 'work' ? ' work' : ''}`)
      input.id = 'check-answer'
      input.placeholder = answerPlaceholder(check)
      input.setAttribute('aria-label', answerPlaceholder(check))
      if (input instanceof HTMLInputElement) {
        input.type = 'text'
        if (check.kind === 'number') input.inputMode = 'decimal'
      } else {
        input.rows = check.kind === 'work' ? 5 : 3
      }
      form.appendChild(input)
    }
    const confidence = node('div', 'confidence-row')
    confidence.appendChild(node('span', '', '你对这个答案有多确定？'))
    ;[['sure', '很确定'], ['unsure', '有点犹豫'], ['guess', '猜的']].forEach(([value, label]) => {
      const button = node('button', 'confidence', label)
      button.type = 'button'
      button.classList.toggle('active', state.confidence === value)
      button.addEventListener('click', () => {
        state.confidence = value
        confidence.querySelectorAll('.confidence').forEach((item) => item.classList.remove('active'))
        button.classList.add('active')
      })
      confidence.appendChild(button)
    })
    form.appendChild(confidence)
    if (check.hints?.length) {
      const hintButton = node('button', 'btn small ghost', state.hintsShown ? `再看一条提示（${state.hintsShown}/${check.hints.length}）` : '给我一点提示')
      hintButton.type = 'button'
      hintButton.disabled = state.hintsShown >= check.hints.length
      hintButton.addEventListener('click', () => {
        state.hintsShown = Math.min(check.hints.length, state.hintsShown + 1)
        state.hintsUsed = state.hintsShown
        renderCheck(state.session)
      })
      form.appendChild(hintButton)
      if (state.hintsShown) {
        const hints = node('div', 'hints')
        for (let index = 0; index < state.hintsShown; index += 1) {
          hints.appendChild(node('div', '', `提示 ${index + 1}：${check.hints[index]}`))
        }
        form.appendChild(hints)
      }
    }
    const actions = node('div', 'check-actions')
    actions.appendChild(node('span', 'muted tiny', latest ? '可以修正后再次提交' : '提交后会立即反馈'))
    const submit = node('button', 'btn primary', latest ? '再次提交' : '提交答案')
    submit.type = 'button'
    submit.addEventListener('click', () => withBusy(submit, () => submitAnswer(check)))
    actions.appendChild(submit)
    form.appendChild(actions)
    body.appendChild(form)
    slot.appendChild(card)
  }

  function checkKind(kind) {
    return { choice: '选择', blank: '填空', number: '计算', short: '简答', work: '过程题' }[kind] || '理解'
  }

  function answerPlaceholder(check) {
    if (check.kind === 'number') return check.unit ? `输入数字（单位：${check.unit}）` : '输入数字或分数'
    if (check.kind === 'blank') return '填写关键词'
    if (check.kind === 'short') return '用自己的话回答'
    return '写下你的推导过程'
  }

  function asideLabel(kind) {
    return { question: '举手提问', reexplain: '换个讲法', correction: '订正' }[kind] || '延伸'
  }

  function clip(value, length) {
    const text = String(value ?? '').replace(/\s+/g, ' ').trim()
    return text.length > length ? `${text.slice(0, length)}…` : text
  }
  function renderOp(op) {
    const type = op.type || op.t
    if (type === 'title' || type === 'h' || type === 'p' || type === 'note') {
      const section = node('div', `board-section${type === 'note' ? ' note-op' : ''}`)
      if (type === 'title' || type === 'h') {
        const title = node(type === 'title' ? 'h2' : 'h4')
        appendRich(title, op.text)
        section.appendChild(title)
      } else {
        const paragraph = node('p')
        appendRich(paragraph, op.text)
        section.appendChild(paragraph)
      }
      return section
    }
    if (type === 'math') {
      const formula = node('div', 'formula')
      appendFormula(formula, op.tex || op.text || '')
      if (op.caption) formula.appendChild(node('span', 'caption-op', op.caption))
      return formula
    }
    if (type === 'list') {
      const list = node(op.ordered ? 'ol' : 'ul', 'board-section')
      for (const item of op.items || []) {
        const row = document.createElement('li')
        appendRich(row, item)
        list.appendChild(row)
      }
      return list
    }
    if (type === 'table') {
      const wrapper = node('div', 'board-section')
      const table = node('table', 'board-table')
      ;(op.rows || []).forEach((row, rowIndex) => {
        const tr = document.createElement('tr')
        for (const cell of row) {
          const td = document.createElement(rowIndex === 0 ? 'th' : 'td')
          appendRich(td, cell)
          tr.appendChild(td)
        }
        table.appendChild(tr)
      })
      wrapper.appendChild(table)
      if (op.caption) wrapper.appendChild(node('span', 'caption-op', op.caption))
      return wrapper
    }
    if (type === 'code') {
      const wrapper = node('div', 'board-section')
      wrapper.appendChild(node('pre', 'board-code', op.code || op.text || ''))
      if (op.caption) wrapper.appendChild(node('span', 'caption-op', op.caption))
      return wrapper
    }
    if (type === 'svg' && op.svg) {
      const wrapper = node('div', 'board-section')
      const image = document.createElement('img')
      image.className = 'board-figure'
      image.alt = op.caption || '板书示意图'
      image.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(op.svg)}`
      wrapper.appendChild(image)
      if (op.caption) wrapper.appendChild(node('span', 'caption-op', op.caption))
      return wrapper
    }
    if (type === 'page') {
      const wrapper = node('div', 'board-section')
      const rule = node('div')
      rule.style.cssText = 'height:1px;background:rgba(237,247,238,.18);margin:16px 0 10px'
      wrapper.appendChild(rule)
      if (op.text) wrapper.appendChild(node('h4', '', op.text))
      return wrapper
    }
    if (type === 'mark' && op.text) return node('div', 'note-op', op.text)
    return document.createDocumentFragment()
  }

  function renderLibrary() {
    const container = $('#library-content')
    if (!container) return
    clear(container)
    const search = ($('#lesson-search')?.value || '').trim().toLowerCase()
    const lessons = state.lessons.filter((lesson) => {
      if (!search) return true
      return [lesson.title, lesson.courseTitle, lesson.unitTitle, lesson.summary, ...(lesson.tags || [])].join(' ').toLowerCase().includes(search)
    })
    if (!lessons.length) {
      const empty = node('div', 'empty-large')
      const inner = node('div')
      inner.appendChild(node('strong', '', search ? '没有找到匹配课程' : '课程库还是空的'))
      inner.appendChild(node('p', '', search ? '换个关键词试试。' : '先载入示例课，或由 Agent 通过 teacher.lesson_create 写入结构化课程。'))
      if (!search) {
        const actions = node('div', 'toolbar')
        actions.style.justifyContent = 'center'
        const sample = node('button', 'btn small primary', '载入示例课')
        sample.addEventListener('click', () => withBusy(sample, loadSample))
        actions.append(sample)
        inner.appendChild(actions)
      }
      empty.appendChild(inner)
      container.appendChild(empty)
      return
    }
    const grid = node('div', 'library-grid')
    for (const lesson of lessons) {
      const card = node('article', 'lesson-card')
      card.appendChild(node('span', 'lesson-course', lesson.courseTitle || lesson.unitTitle || '个人课堂'))
      card.appendChild(node('h2', '', lesson.title))
      card.appendChild(node('p', '', lesson.summary || lesson.tags?.join(' · ') || '结构化课堂板书与随堂检查。'))
      const meta = node('div', 'lesson-meta')
      meta.append(node('span', 'pill', `${lesson.totalSteps} 步`))
      if (lesson.totalChecks) meta.appendChild(node('span', 'pill', `${lesson.totalChecks} 道检查`))
      if (lesson.estimatedMinutes) meta.appendChild(node('span', 'pill', `${lesson.estimatedMinutes} 分钟`))
      if (lesson.completedSessions) meta.appendChild(node('span', 'pill', `完成 ${lesson.completedSessions} 次`))
      card.appendChild(meta)
      const actions = node('div', 'toolbar')
      actions.style.marginTop = '14px'
      const open = node('button', 'btn small primary', state.session?.lesson?.id === lesson.id ? '继续课堂' : (lesson.activeSessionId ? '恢复课堂' : '开始学习'))
      open.addEventListener('click', () => withBusy(open, () => startLesson(lesson.id)))
      const exportButton = node('button', 'btn small ghost', '导出')
      exportButton.addEventListener('click', () => withBusy(exportButton, () => exportLesson(lesson.id)))
      actions.append(open, exportButton)
      card.appendChild(actions)
      grid.appendChild(card)
    }
    container.appendChild(grid)
  }

  function renderProgress() {
    const mastery = $('#mastery-list')
    const mistakes = $('#mistake-list')
    if (!mastery || !mistakes) return
    clear(mastery)
    clear(mistakes)
    $('#mastery-count').textContent = `${state.mastery.length} 个`
    if (!state.mastery.length) mastery.appendChild(node('p', 'muted tiny', '完成随堂检查后，这里会出现知识点掌握度。'))
    const stage = { new: '未开始', weak: '薄弱', learning: '学习中', proficient: '熟练', mastered: '掌握' }
    for (const concept of state.mastery) {
      const row = node('div', 'mastery-row')
      const top = node('div', 'mastery-top')
      const name = node('span', 'mastery-name', concept.label || concept.conceptId)
      name.appendChild(node('span', 'mastery-stage', stage[concept.stage] || concept.stage))
      const percent = concept.percent ?? Math.round((concept.pKnown || 0) * 100)
      top.append(name, node('span', 'mastery-percent', `${percent}%`))
      const track = node('div', 'progress-track')
      const fill = node('div', 'progress-fill')
      fill.style.width = `${percent}%`
      track.appendChild(fill)
      row.append(top, track)
      if (concept.misconceptions?.length) row.appendChild(node('p', 'muted tiny', '需要重新讲清：你曾在很确定时答错。'))
      mastery.appendChild(row)
    }
    const openMistakes = state.mistakes.filter((item) => !item.resolvedAt)
    $('#mistake-count').textContent = `${openMistakes.length} 道`
    if (!state.mistakes.length) mistakes.appendChild(node('p', 'muted tiny', '目前没有错题。'))
    for (const mistake of state.mistakes) {
      const row = node('div', 'mistake-row')
      if (mistake.resolvedAt) row.style.opacity = '.58'
      row.appendChild(node('div', 'mistake-mark', mistake.resolvedAt ? '✓' : '!'))
      const copy = node('div', 'mistake-copy')
      copy.appendChild(node('b', '', mistake.lessonTitle))
      copy.appendChild(node('p', '', mistake.prompt))
      copy.appendChild(node('span', 'muted tiny', mistake.resolvedAt ? '已解决' : mistake.due ? `今天可回练 · 错了 ${mistake.wrongCount} 次` : `明天开始回练 · 错了 ${mistake.wrongCount} 次`))
      row.appendChild(copy)
      if (!mistake.resolvedAt) {
        const retry = node('button', 'btn small', '回到题目')
        retry.addEventListener('click', () => withBusy(retry, () => startFromCheck(mistake.lessonId, mistake.checkId)))
        row.appendChild(retry)
      }
      mistakes.appendChild(row)
    }
    const nextMistake = openMistakes.find((item) => item.due) || openMistakes[0]
    $('#review-due').disabled = !nextMistake
  }
  async function startLesson(lessonId, options = {}) {
    const view = await call('teacher.session_start', {
      lessonId,
      restart: Boolean(options.restart),
      mode: options.mode || 'lesson',
      ...(options.startCheckId ? { startCheckId: options.startCheckId } : {}),
      ...(options.startStepId ? { startStepId: options.startStepId } : {}),
      ...(options.restart || options.startCheckId || options.startStepId ? { idempotencyKey: newId('start-session') } : {}),
    })
    if (signal.aborted) return
    state.session = view
    state.checkKey = ''
    state.choice = null
    state.confidence = 'unsure'
    state.hintsUsed = 0
    state.hintsShown = 0
    state.revealedOps = Number.POSITIVE_INFINITY
    switchView('classroom')
    renderBoard()
    await refreshLearningData()
  }

  async function startFromCheck(lessonId, checkId) {
    await startLesson(lessonId, { startCheckId: checkId, mode: 'review', restart: true })
  }

  async function loadSample() {
    const lesson = await call('teacher.sample_create', { idempotencyKey: 'ui-builtin-pythagoras-v1' })
    if (signal.aborted) return
    await startLesson(lesson.id)
    await refreshLibraryOnly()
  }

  async function refreshLearningData() {
    const results = await Promise.allSettled([
      call('teacher.status'),
      call('teacher.mastery_list', {}),
      call('teacher.mistakes_list', { includeResolved: true, limit: 100 }),
    ])
    if (signal.aborted) return
    if (results[0].status === 'fulfilled') state.status = results[0].value
    if (results[1].status === 'fulfilled') {
      state.mastery = results[1].value.concepts || []
      state.recommendation = results[1].value.recommendation || 'continue'
    }
    if (results[2].status === 'fulfilled') state.mistakes = results[2].value.mistakes || []
    renderStatus()
    renderProgress()
  }

  async function refreshLibraryOnly() {
    const result = await call('teacher.lesson_list', {})
    if (signal.aborted) return
    state.lessons = result.lessons || []
    renderLibrary()
    renderStatus()
  }

  async function submitAnswer(check) {
    let answer
    if (check.kind === 'choice') {
      if (state.choice === null) {
        showToast('先选择一个答案')
        return
      }
      answer = state.choice
    } else {
      const input = $('#check-answer')
      const value = input?.value?.trim() || ''
      if (!value) {
        showToast('先写出你的答案')
        input?.focus()
        return
      }
      answer = value
    }
    const result = await call('teacher.session_answer', {
      sessionId: state.session.session.id,
      checkId: check.id,
      answer,
      answerKey: newId('answer'),
      confidence: state.confidence,
      hintsUsed: state.hintsUsed,
    })
    if (signal.aborted) return
    state.session = result.session
    state.checkKey = ''
    state.choice = null
    state.confidence = 'unsure'
    state.hintsUsed = 0
    state.hintsShown = 0
    renderBoard()
    await refreshLearningData()
    if (result.answer.needsReview) showToast('答案已保存，等待老师复核')
    else if (result.answer.correct) showToast('回答正确，可以继续下一步')
  }

  async function moveSession(delta) {
    if (!state.session) return
    stopPlayback()
    const expectedIndex = state.session.session.currentIndex
    try {
      const view = await call('teacher.session_advance', {
        sessionId: state.session.session.id,
        delta,
        expectedIndex,
      })
      if (signal.aborted) return
      state.session = view
      state.checkKey = ''
      state.choice = null
      state.hintsUsed = 0
      state.hintsShown = 0
      state.revealedOps = Number.POSITIVE_INFINITY
      renderBoard()
      await refreshLearningData()
    } catch (error) {
      if (/check before advancing/i.test(error.message)) showToast('请先完成当前随堂检查')
      else if (/changed/i.test(error.message)) {
        showToast('课堂进度已在另一处更新，正在刷新')
        await refreshAll()
      } else showToast(error.message)
    }
  }

  async function seekTo(index) {
    if (!state.session) return
    stopPlayback()
    try {
      const view = await call('teacher.session_seek', {
        sessionId: state.session.session.id,
        targetIndex: index,
        expectedIndex: state.session.session.currentIndex,
      })
      if (signal.aborted) return
      state.session = view
      state.checkKey = ''
      state.revealedOps = Number.POSITIVE_INFINITY
      renderBoard()
    } catch (error) {
      showToast(error.message)
    }
  }

  function stopPlayback() {
    clearInterval(playbackTimer)
    clearTimeout(playbackFinishTimer)
    playbackTimer = null
    playbackFinishTimer = null
    state.playing = false
    try { speechSynthesis.cancel() } catch { /* Local speech is optional. */ }
    updatePlayButton()
  }

  function updatePlayButton() {
    const button = $('#play-step')
    if (button) button.textContent = state.playing ? '■ 停讲' : '▶ 开讲'
  }

  function beginPlayback(withVoice = true) {
    if (signal.aborted || !state.session?.currentStep) return
    if (state.playing) {
      stopPlayback()
      state.revealedOps = Number.POSITIVE_INFINITY
      renderBoard()
      return
    }
    stopPlayback()
    const step = state.session.currentStep
    state.playing = true
    state.revealedOps = 0
    renderBoard()
    updatePlayButton()
    const ops = stepOperations(step)
    const speed = Number($('#speed').value) || 1
    const interval = Math.max(480, Math.min(2200, ((step.say?.length || 40) * 60) / Math.max(1, Math.min(ops.length, 8)) / speed))
    let revealed = 0
    if (ops.length) {
      playbackTimer = setInterval(() => {
        if (!state.playing) return
        revealed += 1
        state.revealedOps = revealed
        renderBoard()
        if (revealed >= ops.length) {
          clearInterval(playbackTimer)
          playbackTimer = null
          playbackFinishTimer = setTimeout(() => {
            state.playing = false
            state.revealedOps = Number.POSITIVE_INFINITY
            renderBoard()
          }, 900 / speed)
        }
      }, interval)
    } else {
      playbackFinishTimer = setTimeout(() => {
        state.playing = false
        renderBoard()
      }, Math.max(1600, Math.min(9000, (step.say?.length || 30) * 70 / speed)))
    }
    if (withVoice && 'speechSynthesis' in globalThis && 'SpeechSynthesisUtterance' in globalThis) {
      try {
        const utterance = new SpeechSynthesisUtterance(step.say || '')
        utterance.lang = state.session.lesson.language || 'zh-CN'
        utterance.rate = speed
        utterance.onend = () => {
          if (!state.playing) return
          state.revealedOps = Number.POSITIVE_INFINITY
          state.playing = false
          clearInterval(playbackTimer)
          clearTimeout(playbackFinishTimer)
          renderBoard()
        }
        utterance.onerror = () => {
          if (state.playing) showToast('本地语音未能播放，板书仍会继续显示')
        }
        speechSynthesis.speak(utterance)
      } catch {
        showToast('当前环境不支持本地语音，已切换为板书播放')
      }
    } else if (withVoice) {
      showToast('当前环境不支持本地语音，已切换为板书播放')
    }
  }

  async function exportLesson(lessonId = state.session?.session?.lessonId) {
    if (!lessonId) {
      showToast('先打开一门课')
      return
    }
    try {
      const result = await call('teacher.lesson_export', { lessonId })
      if (signal.aborted) return
      const blob = new Blob([result.content || ''], { type: result.contentType || 'text/markdown;charset=utf-8' })
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = result.filename || `lesson-${lessonId}.md`
      document.body.appendChild(anchor)
      anchor.click()
      anchor.remove()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (error) {
      showToast(error.message)
    }
  }

  function bindEvents() {
    $all('.rail-button').forEach((button) => {
      button.addEventListener('click', () => {
        $all('.rail-button').forEach((item) => item.setAttribute('aria-pressed', String(item === button)))
        switchView(button.dataset.view)
      })
    })
    root.addEventListener('keydown', (event) => {
      const target = event.target
      if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement || target instanceof HTMLSelectElement || target instanceof HTMLButtonElement || target instanceof HTMLAnchorElement) return
      if (event.key === 'ArrowLeft' && !$('#prev-step').disabled) {
        event.preventDefault()
        withBusy($('#prev-step'), () => moveSession(-1))
      } else if (event.key === 'ArrowRight' && !$('#next-step').disabled) {
        event.preventDefault()
        withBusy($('#next-step'), () => moveSession(1))
      } else if (event.key === ' ' && state.session?.currentStep) {
        event.preventDefault()
        beginPlayback(true)
      } else if (event.key === 'Escape' && state.playing) {
        event.preventDefault()
        stopPlayback()
        state.revealedOps = Number.POSITIVE_INFINITY
        renderBoard()
      }
    }, { signal })
    $('#refresh').addEventListener('click', (event) => withBusy(event.currentTarget, refreshAll))
    $('#export').addEventListener('click', (event) => withBusy(event.currentTarget, () => exportLesson()))
    $('#library-sample').addEventListener('click', (event) => withBusy(event.currentTarget, loadSample))
    $('#lesson-search').addEventListener('input', renderLibrary)
    $('#open-progress').addEventListener('click', () => switchView('progress'))
    $('#prev-step').addEventListener('click', (event) => withBusy(event.currentTarget, () => moveSession(-1)))
    $('#next-step').addEventListener('click', (event) => withBusy(event.currentTarget, () => moveSession(1)))
    $('#play-step').addEventListener('click', () => beginPlayback(true))
    $('#replay').addEventListener('click', () => beginPlayback(false))
    $('#review-due').addEventListener('click', (event) => {
      const open = state.mistakes.filter((item) => !item.resolvedAt)
      const next = open.find((item) => item.due) || open[0]
      if (!next) return
      withBusy(event.currentTarget, () => startFromCheck(next.lessonId, next.checkId))
    })
  }

  const panel = document.createElement('div')
  panel.className = 'plugin-root'
  panel.innerHTML = template
  root.appendChild(panel)
  bindEvents()
  refreshAll().catch((error) => {
    if (signal.aborted) return
    showToast(error.message)
    renderAll()
  })
  return () => {
    state.refreshToken += 1
    stopPlayback()
    clearTimeout(toastTimer)
    toastTimer = null
    root.replaceChildren()
  }
}

