import { template } from './template.js'
import { chartSvg } from './vendor/dsh/charts.js'
import { plotSvg, preparePlot } from './vendor/dsh/plot.js'
import { normalizePlot, defaultValues, plotCurveLabels } from './vendor/dsh/plot-core.js'
import { sanitizeSvg, animationDocument, reportedAnimationError, reportedAnimationHeight, ANIMATION_MAX_HEIGHT } from './vendor/dsh/sanitize.js'

const root = document.getElementById('app-root')
const abort = new AbortController()
const signal = abort.signal
window.addEventListener('pagehide', () => abort.abort(), { once: true })

const $ = (selector) => root.querySelector(selector)
const $all = (selector) => root.querySelectorAll(selector)

  const state = {
    view: 'home',
    exam: null,
    projectDetail: null,
    papers: [],
    paper: null,
    paperResults: null,
    paperAnswers: {},
    paperTimer: null,
    paperRun: null,
    paperReveal: false,
    navFolded: false,
    homeDraft: '',
    dashboard: null,
    courses: [],
    practices: [],
    cards: [],
    plan: [],
    library: [],
    profile: null,
    pending: [],
    course: null,
    courseTab: 'outline',
    courseFilter: 'all',
    intake: null,
    courseProposal: null,
    job: null,
    jobs: [],
    jobAbort: null,
    session: null,
    sessionNavigating: false,
    mode: 'course',
    attachments: [],
    attachmentFiles: [],
    dispatchedRequests: new Set(),
    requestFiles: new Map(),
    requestKind: 'question',
    webResearch: false,
    choice: null,
    confidence: 'unsure',
    hintsUsed: 0,
    hintsShown: 0,
    checkKey: '',
    playing: false,
    revealedOps: Number.POSITIVE_INFINITY,
    practiceSession: null,
    practiceIndex: 0,
    practiceChoice: null,
    practiceConfidence: 'unsure',
    practiceHintsShown: 0,
    practiceFeedback: '',
    cardIndex: 0,
    cardRevealed: false,
    chatMessages: [],
    chatBusy: false,
    chatAbort: null,
    chatDraft: '',
    sideChatDraft: '',
    refreshToken: 0,
    boardTheme: 'auto',
    captionsVisible: true,
    muted: false,
    assistMode: 'explain',
    assistThread: [],
    assistBusy: false,
    studioBusy: false,
    shorts: [],
    shortsBusy: false,
    materialQuery: '',
    extraLibrary: [],
    boardNotes: [],
    textSize: 'normal',
    voiceAuto: true,
    voiceEngine: 'browser',
    voiceRate: 1,
    boardFont: 'hand',
    boardView: 'canvas',
    autoPlay: true,
    settingsBusy: false,
    studioItems: [],
    studioKind: 'sheet',
    studioItem: null,
    studioCourseId: '',
    shortsItems: [],
    assistItem: null,
    assistSteps: [],
    assistPlayback: null,
    assistOpIndex: 0,
    assistPlaying: false,
    assistItemIndex: 0,
    asideBusy: false,
    asidePreviewId: '',
    classroomPanelOpen: true,
    materialFilter: 'all',
    materialSearchTimer: null,
    materialPreview: null,
    planMeta: null,
    planMonth: '',
    planSelected: '',
    boardPage: 0,
    lastBoardActivePage: -1,
    syncPlay: null,
    syncSentence: 0,
    compactBoardPage: 0,
    lastCompactBoardActivePage: -1,
    materialSearchResults: null,
  }
  let playbackTimer = null
  let playbackFinishTimer = null
  let playbackSeq = 0
  let playbackRaf = null
  let playbackRun = null
  let toastTimer = null
  try {
    state.navFolded = localStorage.getItem('teacher.navFolded') === '1'
    state.homeDraft = localStorage.getItem('teacher.homeDraft') || ''
    const storedBoardTheme = localStorage.getItem('teacher.boardTheme')
    state.boardTheme = ['auto', 'light', 'dark'].includes(storedBoardTheme) ? storedBoardTheme : 'auto'
    state.textSize = localStorage.getItem('teacher.textSize') || 'normal'
    state.voiceAuto = localStorage.getItem('teacher.voiceAuto') !== 'off'
    state.boardFont = localStorage.getItem('teacher.boardFont') === 'standard' ? 'standard' : 'hand'
    state.boardView = localStorage.getItem('teacher.boardView') === 'pages' ? 'pages' : 'canvas'
  } catch { /* optional preference storage */ }

  function saveHomeDraft(value) {
    state.homeDraft = String(value ?? '')
    try { localStorage.setItem('teacher.homeDraft', state.homeDraft) } catch { /* optional draft storage */ }
  }

  function newId(prefix) {
    const random = globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random().toString(36).slice(2)}`
    return `${prefix}-${random}`
  }

  function hostBridge() {
    const bridge = globalThis.syntropyPluginApp
    if (!bridge || typeof bridge.invoke !== 'function') {
      throw new Error('当前环境不支持插件应用桥接，请在 Syntropy 桌面端打开。')
    }
    return bridge
  }

  async function call(method, params = {}, options = {}) {
    if (signal.aborted) throw new DOMException('插件界面已关闭', 'AbortError')
    return await hostBridge().invoke(method, params, {
      signal: options.signal || signal,
      ...(options.onEvent ? { onEvent: options.onEvent } : {}),
    })
  }

  function node(tag, className, text) {
    const element = document.createElement(tag)
    if (className) element.className = className
    if (text !== undefined) element.textContent = String(text)
    return element
  }

  function localDay(date = new Date()) {
    const y = date.getFullYear()
    const m = String(date.getMonth() + 1).padStart(2, '0')
    const d = String(date.getDate()).padStart(2, '0')
    return `${y}-${m}-${d}`
  }

  function clear(element) {
    if (element) element.replaceChildren()
  }

  function appendTextWithBreaks(parent, value) {
    String(value ?? '').split('\n').forEach((line, index) => {
      if (index > 0) parent.appendChild(document.createElement('br'))
      parent.appendChild(document.createTextNode(line))
    })
  }

  const texCache = new Map()

  function renderTex(value, display = false) {
    const tex = String(value ?? '').trim()
    if (!tex) return ''
    const key = `${display ? 'D' : 'I'}${tex}`
    let html = texCache.get(key)
    if (html === undefined) {
      try {
        if (!window.katex?.renderToString) throw new Error('katex unavailable')
        html = window.katex.renderToString(tex, {
          displayMode: display,
          throwOnError: false,
          strict: 'ignore',
          trust: false,
          maxSize: 30,
          maxExpand: 600,
          output: 'htmlAndMathml',
        })
      } catch {
        html = ''
      }
      if (texCache.size > 2000) texCache.clear()
      texCache.set(key, html)
    }
    return html
  }

  // Normalizes the common shapes a model writes before investing in a lot of
  // prompt tokens: display delimiters, \( \), \[ \], \\$ and unmatched braces.
  function normalizeTex(raw) {
    let tex = String(raw ?? '').trim()
    tex = tex.replace(/^\$\$|\$\$$/g, '').replace(/^\\\(|\\\)$/g, '').replace(/^\\\[|\\\]$/g, '').replace(/^\$|\$$/g, '')
    tex = tex.replace(/\r\n?/g, '\n')
    return tex.trim()
  }

  function appendTex(parent, raw, display = false) {
    const tex = normalizeTex(raw)
    if (!tex) return
    const host = node(display ? 'div' : 'span', display ? 'tex-display' : 'tex-inline')
    const html = renderTex(tex, display)
    if (html) {
      host.innerHTML = html
    } else {
      host.classList.add('tex-fallback')
      host.textContent = tex
    }
    parent.appendChild(host)
  }

  function appendRich(parent, value) {
    const text = String(value ?? '')
    const pattern = /(\*\*[^*\n]+\*\*|\*[^*\n]+\*|`[^`\n]+`|\$\$[\s\S]+?\$\$|\\\[[\s\S]+?\\\]|\\\([\s\S]+?\\\)|\$[^$\n]+\$)/g
    let cursor = 0
    for (const match of text.matchAll(pattern)) {
      if (match.index > cursor) appendTextWithBreaks(parent, text.slice(cursor, match.index))
      const token = match[0]
      if (token.startsWith('**')) {
        const strong = document.createElement('strong')
        appendTextWithBreaks(strong, token.slice(2, -2))
        parent.appendChild(strong)
      } else if (token.startsWith('*') && !token.startsWith('**')) {
        const mark = document.createElement('mark')
        appendTextWithBreaks(mark, token.slice(1, -1))
        parent.appendChild(mark)
      } else if (token.startsWith('$') || token.startsWith('\\(') || token.startsWith('\\[')) {
        const display = token.startsWith('$$') || token.startsWith('\\[')
        const body = token.startsWith('$$') ? token.slice(2, -2) : token.startsWith('\\(') ? token.slice(2, -2) : token.startsWith('\\[') ? token.slice(2, -2) : token.slice(1, -1)
        appendTex(parent, body, display)
      } else {
        parent.appendChild(node('code', '', token.slice(1, -1)))
      }
      cursor = match.index + token.length
    }
    if (cursor < text.length) appendTextWithBreaks(parent, text.slice(cursor))
  }

  function appendFormula(parent, value) {
    appendTex(parent, value, true)
  }

  // Kept for callers that used the old name.
  function appendMath(parent, value, display = false) {
    appendTex(parent, value, display)
  }

  function appendOption(parent, value) {
    const text = String(value ?? '')
    // Choice options are plain labels and sometimes contain inline LaTeX such as $(3,0)$.
    if (/\$[^$]+\$/.test(text)) {
      appendRich(parent, text)
      return
    }
    parent.appendChild(document.createTextNode(text))
  }

  function clip(value, length) {
    const text = String(value ?? '').replace(/\s+/g, ' ').trim()
    return text.length > length ? `${text.slice(0, length)}…` : text
  }

  function isMistakeDue(item) {
    if (typeof item?.due === 'boolean') return item.due
    if (!item?.dueAt) return false
    const dueAt = Date.parse(item.dueAt)
    return Number.isFinite(dueAt) && dueAt <= Date.now()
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
      if (button?.isConnected) button.disabled = false
    }
  }

  function switchView(view) {
    if (view !== 'classroom' && state.playing) stopPlayback()
    state.view = view
    $all('.view').forEach((section) => section.classList.toggle('active', section.id === `view-${view}`))
    $all('[data-view]').forEach((button) => button.classList.toggle('active', button.dataset.view === view))
    document.body?.setAttribute('data-teacher-view', view)
    if (view === 'courses') renderCourses()
    renderJobPanel()
    if (view === 'practice') renderPractice()
    if (view === 'plan') renderPlan()
    if (view === 'library') renderLibrary()
    if (view === 'profile') renderProfile()
    if (view === 'classroom') { closeClassMenus(); renderBoard() }
    if (view === 'chat') renderChat()
    if (view === 'assist') renderAssist()
    if (view === 'studio') renderStudio()
    if (view === 'shorts') renderShorts()
    if (view === 'settings') renderSettings()
    if (view === 'about') renderAbout()
    if (view === 'exam') renderExam()
    if (view === 'paper') renderPaper()
    if (view === 'project') renderProject()
    root.classList.toggle('in-classroom', view === 'classroom')
    root.classList.toggle('nav-folded', state.navFolded || view === 'classroom')
    document.body?.setAttribute('data-nav-folded', (state.navFolded || view === 'classroom') ? '1' : '0')
    if (view !== 'paper') stopPaperTimer()
    applyDisplayPrefs()
    updateTopbar()
    $('.content')?.scrollTo?.({ top: 0, behavior: 'smooth' })
    globalThis.scrollTo?.({ top: 0, behavior: 'smooth' })
  }

  function updateTopbar() {
    const labels = {
      home: ['学习工作台', '今天想弄懂什么？'],
      courses: ['学习库', '我的课程'],
      course: [state.course?.status === 'ready' ? '课程详情' : '课程蓝图', state.course?.title || '课程'],
      practice: ['主动回忆', '练习与复习'],
      plan: ['节奏', '学习计划'],
      library: ['学习资料', '资料库'],
      profile: ['因材施教', '我的画像'],
      classroom: ['正在上课', state.session?.lesson?.title || '课堂'],
      chat: ['插件自有对话', '和老师聊聊'],
      assist: ['即时答疑', '问一个正在卡住的问题'],
      materials: ['学习资料', '资料库'],
      studio: ['学习工具', '把知识变成可复习的材料'],
      shorts: ['讲解短片', '两分钟看懂一个知识点'],
      settings: ['设置', '学习体验'],
      about: ['关于', 'AI 教师黑板'],
      exam: ['备考', state.exam?.title || '考试准备'],
      project: ['实战项目', state.projectDetail?.project?.title || '项目'],
      paper: ['模拟卷', state.paper?.paper?.title || '模拟卷'],
    }
    const [eyebrow, title] = labels[state.view] || labels.home
    if ($('#top-eyebrow')) $('#top-eyebrow').textContent = eyebrow
    if ($('#top-title')) $('#top-title').textContent = title
    if ($('#top-export')) $('#top-export').hidden = state.view !== 'classroom' || !state.session?.session?.lessonId
  }

  async function refreshAll() {
    const token = ++state.refreshToken
    const results = await Promise.allSettled([
      call('teacher.dashboard'),
      call('teacher.practice_list'),
      call('teacher.flashcard_list', { dueOnly: true }),
      call('teacher.library_list'),
      call('teacher.plan_get', { days: 14 }),
      call('teacher.session_current'),
      call('teacher.chat_list', { limit: 100 }),
      call('teacher.settings_get'),
      call('teacher.studio_list'),
      call('teacher.short_list'),
      call('teacher.paper_list', {}),
      call('teacher.job_list', { limit: 20 }),
    ])
    if (signal.aborted || token !== state.refreshToken) return
    const failures = []
    results.forEach((result, index) => {
      if (result.status !== 'fulfilled') {
        failures.push(result.reason)
        return
      }
      if (index === 0) {
        state.dashboard = result.value
        state.courses = result.value.courses || []
        state.pending = result.value.pendingRequests || []
        state.profile = result.value.profile || {}
      }
      if (index === 1) state.practices = result.value.sets || []
      if (index === 2) state.cards = result.value.cards || []
      if (index === 3) state.library = result.value.materials || []
      if (index === 4) { state.plan = Array.isArray(result.value) ? result.value : (result.value.days || []); state.planMeta = Array.isArray(result.value) ? null : result.value }
      if (index === 5) {
        const nextSession = result.value.session || null
        state.session = nextSession
        if (nextSession) {
          if (state.asidePreviewId && Array.isArray(nextSession.asides)) {
            const preview = nextSession.asides.find((aside) => aside.id === state.asidePreviewId)
            if (preview) nextSession.asidePreview = preview
          }
          if (!nextSession.asidePreview) state.asidePreviewId = ''
        }
      }
      if (index === 6) state.chatMessages = result.value.messages || []
      if (index === 7) state.settingsRemote = result.value.settings || null
      if (index === 8) state.studioItems = result.value.items || []
      if (index === 9) state.shortsItems = result.value.items || []
      if (index === 10) state.papers = result.value.papers || []
      if (index === 11) state.jobs = result.value.jobs || []
    })
    if (state.settingsRemote) {
      const remote = state.settingsRemote
      if (remote.boardTheme) state.boardTheme = remote.boardTheme
      if (remote.textSize) state.textSize = remote.textSize === 'standard' ? 'normal' : remote.textSize
      if (remote.boardFont) state.boardFont = remote.boardFont
      if (remote.boardView) state.boardView = remote.boardView
      if (remote.voiceEngine) { state.voiceEngine = remote.voiceEngine; state.muted = remote.voiceEngine === 'off' }
      if (Number.isFinite(remote.voiceRate)) state.voiceRate = remote.voiceRate
      if (typeof remote.autoPlay === 'boolean') state.autoPlay = remote.autoPlay
      if (typeof remote.captions === 'boolean') state.captionsVisible = remote.captions
    }
    if (state.course) {
      const updatedCourse = state.courses.find((course) => course.id === state.course.id)
      if (updatedCourse) state.course = updatedCourse
    }
    restoreUnfinishedJob()
    renderAll()
    if (failures.length) showToast(failures[0].message)
  }

  function jobIsStaleForCourse(job) {
    const course = (state.courses || []).find((item) => item.id === job.courseId)
    if (!course) return false
    if (job.kind === 'blueprint' && course.status !== 'intake') return true
    if (job.kind === 'skeleton' && (course.skeleton?.length || 0) > 0) return true
    if (job.kind === 'questions' && (course.intake?.questions?.length || 0) > 0) return true
    if (job.kind === 'expand' && course.skeleton?.length && (course.units?.length || 0) >= course.skeleton.length) return true
    return false
  }

  function restoreUnfinishedJob() {
    if (state.job && state.job.status === 'running') return
    const unfinished = (state.jobs || []).find((job) => ['queued', 'interrupted', 'failed', 'canceled'].includes(job.status) && !jobIsStaleForCourse(job))
    if (!unfinished) return
    state.job = { ...unfinished }
  }

  function isTransientJobError(error) {
    const message = String(error?.message || error || '').toLowerCase()
    return /(超时|timed out|timeout|连接.*中断|连接.*断|已中断|context canceled|host request canceled|already running|正在运行)/.test(message)
  }

  function retryWait(ms) {
    return new Promise((resolve) => setTimeout(resolve, ms))
  }

  async function retryTransientJob(work, { attempts = 2, signal: abortSignal, onRetry } = {}) {
    let lastError = null
    for (let attempt = 0; attempt <= attempts; attempt += 1) {
      if (abortSignal?.aborted) throw new DOMException('已停止生成', 'AbortError')
      try {
        return await work(attempt)
      } catch (error) {
        lastError = error
        if (abortSignal?.aborted || error?.name === 'AbortError' || attempt >= attempts || !isTransientJobError(error)) throw error
        onRetry?.(attempt + 1, error)
        await retryWait(attempt === 0 ? 900 : 1600)
      }
    }
    throw lastError
  }

  function renderAll() {
    if (state.dashboard?.mistakes) state.mistakes = state.dashboard.mistakes
    renderHome()
    renderIntake()
    renderCourses()
    if (state.course) renderCourseDetail()
    renderPractice()
    renderPlan()
    renderLibrary()
    renderProfile()
    renderStatus()
    renderAbout()
    if (state.view === 'exam') renderExam()
    renderBoard()
    renderChat()
    if (state.view === 'assist') renderAssist()
    if (state.view === 'materials' || state.view === 'library') renderMaterials()
    if (state.view === 'studio') renderStudio()
    if (state.view === 'shorts') renderShorts()
    if (state.view === 'settings') renderSettings()
    renderJobPanel()
    applyDisplayPrefs()
    updateTopbar()
  }

  function aggregateStats() {
    const stats = state.dashboard?.stats || {}
    const openMistakes = (state.dashboard?.mistakes || []).filter((item) => !item.resolvedAt)
    return {
      lessons: stats.lessons ?? state.courses.reduce((sum, item) => sum + (item.totalLessons || 0), 0),
      sessions: stats.sessions ?? 0,
      pendingReviews: stats.pendingReviews ?? 0,
      openMistakes: stats.openMistakes ?? openMistakes.length,
    }
  }

  function renderStatus() {
    const stats = aggregateStats()
    if ($('#sidebar-lessons')) $('#sidebar-lessons').textContent = `${state.courses.length || 0} 门课程`
    if ($('#stat-due')) $('#stat-due').textContent = String(stats.openMistakes || 0)
    if ($('#stat-pending')) $('#stat-pending').textContent = String(stats.pendingReviews || 0)
    if ($('#due-card-count')) $('#due-card-count').textContent = String(state.cards.length)
    if ($('#due-mistake-count')) $('#due-mistake-count').textContent = String(stats.openMistakes || 0)
    if ($('#pending-review-count')) $('#pending-review-count').textContent = String(stats.pendingReviews || 0)
  }

  function courseEmoji(course) {
    if (course?.emoji) return course.emoji
    const text = `${course?.title || ''} ${course?.summary || ''}`
    if (/概率|贝叶斯|统计|随机/.test(text)) return '🎲'
    if (/几何|三角|圆|空间/.test(text)) return '📐'
    if (/物理|运动|力学|波/.test(text)) return '🌀'
    if (/线性|代数|向量|矩阵/.test(text)) return '🧮'
    if (/代码|编程|算法|程序/.test(text)) return '⌨'
    return '📘'
  }

  function renderHome() {
    renderContinue()
    renderToday()
    renderSamples()
    renderPending()
    const row = $('#attachment-row')
    if (row) {
      clear(row)
      row.hidden = !state.attachments.length
      ;(state.attachments || []).forEach((file) => row.appendChild(node('span', 'aha-tag', `${file.name || '资料'} · ${Math.ceil((file.size || 0) / 1024)} KB`)))
    }
  }

  function courseProgressPercent(course) {
    if (!course) return 0
    if (Number.isFinite(Number(course.progressPercent))) return Math.max(0, Math.min(100, Number(course.progressPercent)))
    const total = Number(course.totalLessons) || 0
    return total ? Math.round((Number(course.completedLessons) || 0) * 100 / total) : 0
  }

  function renderContinue() {
    const grid = $('#continue-grid')
    clear(grid)
    const active = state.courses.filter((course) => !course.archived && (course.status !== 'ready' || courseProgressPercent(course) < 100)).slice(0, 3)
    const pending = state.courses.filter((course) => !course.archived && course.status !== 'ready').slice(0, 2)
    const items = active.length || pending.length ? [...new Map([...pending, ...active].map((course) => [course.id, course])).values()] : (state.dashboard?.continueLearning || []).slice(0, 3)
    if (!items.length) {
      const empty = node('div', 'empty-card aha-empty')
      empty.appendChild(node('strong', '', '还没有课程'))
      empty.appendChild(node('p', '', '在首页写下学习目标，或让老师在对话中创建第一门课。'))
      const sample = node('button', 'btn small primary', '开始定制第一门课')
      sample.addEventListener('click', () => { switchView('home'); $('#home-goal')?.focus() })
      empty.appendChild(sample)
      grid.appendChild(empty)
      return
    }
    for (const course of items) {
      const card = node('article', 'continue-card aha-courseCard')
      const top = node('div', 'continue-top aha-courseHead')
      top.appendChild(node('span', 'course-emoji aha-courseEmoji', courseEmoji(course)))
      const copy = node('div', 'continue-copy')
      const title = node('h3', 'aha-courseTitle', course.title)
      title.title = course.title
      copy.appendChild(title)
      const subtitle = course.subtitle || course.summary || ''
      if (subtitle) { const p = node('p', 'aha-courseSub', subtitle); p.title = subtitle; copy.appendChild(p) }
      top.appendChild(copy)
      card.appendChild(top)
      if (course.status === 'ready') {
        const track = node('div', 'progress-track aha-progress')
        const fill = node('div', 'progress-fill')
        fill.style.width = `${courseProgressPercent(course)}%`
        track.appendChild(fill)
        card.appendChild(track)
        const meta = node('div', 'continue-meta')
        meta.append(node('span', '', `${course.completedLessons || 0}/${course.totalLessons || 0} 讲`), node('span', '', `${courseProgressPercent(course)}%`))
        card.appendChild(meta)
      } else {
        card.appendChild(node('span', 'aha-tag', courseStatusLabel(course.status)))
      }
      const action = node('button', 'btn primary full', course.status === 'intake' ? '继续访谈' : (course.status === 'blueprint' ? '查看蓝图' : (course.status === 'skeleton' ? '继续展开' : (course.activeSessionID ? '继续学习' : (course.nextLessonReady ? '开始下一讲' : '进入课程')))))
      action.addEventListener('click', () => withBusy(action, async () => {
        if (course.nextLessonId && course.nextLessonReady) await startLesson(course.nextLessonId)
        else await openCourse(course.id)
      }))
      card.appendChild(action)
      grid.appendChild(card)
    }
  }

  function renderToday() {
    const list = $('#today-list')
    clear(list)
    const today = state.plan?.[0]
    if (!today?.items?.length) {
      list.appendChild(node('p', 'empty-inline', '今天还没有安排。可以继续一门课，或完成一次到期复习。'))
      return
    }
    today.items.forEach((item, index) => {
      const row = node('div', 'schedule-row')
      const marker = node('span', `schedule-marker ${item.kind}`)
      marker.textContent = item.kind === 'review' ? '↻' : item.kind === 'flashcards' ? '▣' : '▶'
      const copy = node('div', 'schedule-copy')
      copy.appendChild(node('strong', '', item.title))
      if (item.courseTitle) copy.appendChild(node('span', '', item.courseTitle))
      const minutes = node('span', 'schedule-minutes', `${item.minutes || 5} 分钟`)
      const action = node('button', 'btn small', item.kind === 'review' ? '复习' : item.kind === 'flashcards' ? '开始' : '学习')
      action.addEventListener('click', () => withBusy(action, async () => {
        if (item.kind === 'flashcards') return switchView('practice')
        if (item.kind === 'review' && item.refId?.includes(':')) {
          const [lessonId, checkId] = item.refId.split(':')
          return startFromCheck(lessonId, checkId)
        }
        if (item.lessonId && item.lessonReady) return startLesson(item.lessonId)
        if (item.courseId) return openCourse(item.courseId)
        return switchView('practice')
      }))
      row.append(marker, copy, minutes, action)
      if (index < today.items.length - 1) row.classList.add('bordered')
      list.appendChild(row)
    })
  }

  function renderSamples() {
    const grid = $('#sample-grid')
    clear(grid)
    const samples = [
      {
        emoji: '📐',
        title: '勾股定理的证明地图',
        summary: '从 3、4、5 直角三角形进入公式、图形和两次随堂检查。',
        action: '立即体验',
        run: loadSample,
      },
      {
        emoji: '🎲',
        title: '贝叶斯思维：一次阳性，你真的病了吗？',
        summary: '从条件概率出发，理解基础比率、证据更新和医学检测悖论。',
        action: '交给老师备课',
        run: () => startSampleCourse('贝叶斯思维：一次阳性，你真的病了吗？'),
      },
    ]
    for (const sample of samples) {
      const card = node('article', 'sample-card aha-courseCard')
      const top = node('div', 'sample-card-top aha-courseHead')
      top.appendChild(node('span', 'course-emoji aha-courseEmoji', sample.emoji))
      top.appendChild(node('h3', 'aha-courseTitle', sample.title))
      top.appendChild(node('span', 'aha-tag', '示例'))
      card.appendChild(top)
      card.appendChild(node('p', 'aha-hint aha-courseSub', sample.summary))
      const button = node('button', 'aha-btn', sample.action)
      button.addEventListener('click', () => withBusy(button, sample.run))
      card.appendChild(button)
      grid.appendChild(card)
    }
  }

  async function startSampleCourse(goal) {
    $('#home-goal').value = goal
    state.mode = 'course'
    $all('#home-modes .mode').forEach((item) => item.classList.toggle('active', item.dataset.mode === 'course'))
    switchView('home')
    await submitHomeGoal(false)
  }

  function chatViews() {
    const views = []
    const mainList = $('#chat-messages')
    const mainInput = $('#chat-input')
    if (mainList) {
      views.push({
        key: 'main',
        form: $('#chat-form'),
        list: mainList,
        input: mainInput,
        send: $('#chat-send'),
        stop: $('#chat-stop'),
        clearButton: $('#chat-clear'),
        draftKey: 'chatDraft',
      })
    }
    const side = state.sideChat
    if (side) {
      views.push({
        key: 'side',
        list: side.querySelector('#side-chat-messages'),
        input: side.querySelector('#side-chat-input'),
        send: side.querySelector('#side-chat-send'),
        stop: side.querySelector('#side-chat-stop'),
        clearButton: null,
        draftKey: 'sideChatDraft',
      })
    }
    return views
  }

  function renderChatList(list, draftKey) {
    if (!list) return
    clear(list)
    if (!state.chatMessages.length) {
      list.appendChild(node('p', 'muted tiny', '还没有消息。问老师一个具体问题，消息会保存在本插件自己的数据库里。'))
    }
    for (const message of state.chatMessages) {
      const row = node('div', `chat-message ${message.role}${message.streaming ? ' streaming' : ''}`)
      row.appendChild(node('span', 'chat-role', message.role === 'user' ? '我' : '老师'))
      const body = node('div', 'chat-content')
      appendRich(body, message.content)
      row.appendChild(body)
      list.appendChild(row)
    }
    list.scrollTop = list.scrollHeight
    if (draftKey) {
      const view = chatViews().find((item) => item.list === list)
      if (view?.input && view.input.value !== state[draftKey]) view.input.value = state[draftKey]
    }
  }

  function renderChat() {
    for (const view of chatViews()) {
      renderChatList(view.list, view.draftKey)
      if (view.send) view.send.disabled = state.chatBusy
      if (view.stop) view.stop.hidden = !state.chatBusy
    }
  }

  function setChatBusy(busy) {
    state.chatBusy = busy
    if (!busy) state.chatAbort = null
    for (const view of chatViews()) {
      if (view.send) view.send.disabled = busy
      if (view.input) view.input.disabled = busy
      if (view.stop) view.stop.hidden = !busy
    }
  }

  function stopChatMessage() {
    const controller = state.chatAbort
    if (!controller || controller.signal.aborted) return
    controller.abort()
  }

  async function loadChat() {
    const result = await call('teacher.chat_list', { limit: 100 })
    if (signal.aborted) return
    state.chatMessages = result.messages || []
    renderChat()
  }

  async function sendChatMessage(content, origin = 'main') {
    const text = String(content || '').trim()
    if (!text || state.chatBusy) return
    if (signal.aborted) return
    const view = chatViews().find((item) => item.key === origin)
    if (view?.input) {
      if (origin === 'side') state.sideChatDraft = ''
      else state.chatDraft = ''
      view.input.value = ''
    }
    const optimistic = { id: 'pending-' + Date.now(), role: 'user', content: text, createdAt: new Date().toISOString() }
    const streaming = { id: 'stream-' + Date.now(), role: 'assistant', content: '', streaming: true, createdAt: new Date().toISOString() }
    state.chatMessages = [...state.chatMessages, optimistic, streaming]
    const controller = new AbortController()
    state.chatAbort = controller
    setChatBusy(true)
    renderChat()
    const replaceStreaming = (updater) => {
      state.chatMessages = state.chatMessages.map((message) => (message.id === streaming.id ? updater(message) : message))
      renderChat()
    }
    try {
      const result = await call('teacher.chat_send', { content: text }, {
        signal: controller.signal,
        onEvent: (event) => {
          if (!event || event.event !== 'delta' || !event.data || typeof event.data.text !== 'string') return
          replaceStreaming((message) => ({ ...message, content: message.content + event.data.text }))
        },
      })
      if (signal.aborted) return
      if (result && result.ok) {
        state.chatMessages = [
          ...state.chatMessages.filter((message) => message.id !== optimistic.id && message.id !== streaming.id),
          result.user,
          result.assistant,
        ].filter(Boolean)
        if (origin === 'assist') state.assistThread = (state.assistThread || []).concat(result.assistant ? [{ role: 'assistant', content: result.assistant.content }] : [])
      } else if (result && result.cancelled) {
        state.chatMessages = [
          ...state.chatMessages.filter((message) => message.id !== optimistic.id && message.id !== streaming.id),
          result.user,
          result.assistant,
        ].filter(Boolean)
        showToast(result.error || '已停止回答')
      } else {
        state.chatMessages = state.chatMessages.filter((message) => message.id !== optimistic.id && message.id !== streaming.id)
        showToast((result && result.error) || '老师暂时没有回复')
      }
    } catch (error) {
      // The preload rejects the moment the user aborts, before the plugin has
      // finished persisting the canceled turn. Keep the already streamed text
      // on screen; the next chat_list refresh reconciles with plugin storage.
      const partial = state.chatMessages.find((message) => message.id === streaming.id)?.content || ''
      const stoppedByUser = controller.signal.aborted || error?.name === 'AbortError'
      state.chatMessages = state.chatMessages.filter((message) => message.id !== streaming.id)
      if (stoppedByUser) {
        state.chatMessages = [
          ...state.chatMessages,
          { ...streaming, content: partial, streaming: false },
        ]
        if (!partial) state.chatMessages = state.chatMessages.filter((message) => message.id !== optimistic.id)
        showToast('已停止回答')
      } else {
        state.chatMessages = state.chatMessages.filter((message) => message.id !== optimistic.id)
        if (partial) state.chatMessages = [...state.chatMessages, { ...streaming, content: partial, streaming: false }]
        if (!signal.aborted) showToast(error.message)
      }
    } finally {
      setChatBusy(false)
      renderChat()
    }
  }

  function mountSideChat() {
    const container = document.createElement('div')
    container.className = 'side-chat'
    container.innerHTML = `
      <div class="panel-heading"><h3>和老师对话</h3><span class="muted tiny">插件自有</span></div>
      <div class="chat-messages" id="side-chat-messages" aria-live="polite"></div>
      <textarea id="side-chat-input" rows="3" placeholder="问老师一个正在卡住的问题…" maxlength="8000"></textarea>
      <div class="composer-actions"><span class="muted tiny" id="chat-state">保存在插件数据库</span><span class="chat-actions"><button class="btn small ghost" id="side-chat-stop" type="button" hidden>停止</button><button class="btn small primary" id="side-chat-send" type="button">发送</button></span></div>
    `
    const host = $('.content') || root
    host.appendChild(container)
    const input = container.querySelector('#side-chat-input')
    const send = container.querySelector('#side-chat-send')
    send.addEventListener('click', () => sendChatMessage(input.value, 'side'))
    container.querySelector('#side-chat-stop').addEventListener('click', stopChatMessage)
    input.addEventListener('keydown', (event) => {
      if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) sendChatMessage(input.value, 'side')
    })
    input.addEventListener('input', () => { state.sideChatDraft = input.value })
    state.sideChat = container
  }

  async function deliverRequest(request, files = []) {
    const text = (request?.prompt || '').trim() || '请结合当前学习进度，继续给我下一步的学习建议。'
    await sendChatMessage(text, 'main')
    return request
  }

  function renderPending() {
    const section = $('#pending-section')
    const list = $('#pending-list')
    clear(list)
    section.hidden = state.pending.length === 0
    for (const request of state.pending) {
      const row = node('div', 'request-row')
      const copy = node('div')
      const delivered = state.dispatchedRequests.has(request.id) || request.status === 'in_progress' || request.status === 'completed'
      copy.appendChild(node('strong', '', requestKindLabel(request.kind)))
      copy.appendChild(node('p', '', request.prompt || '等待老师继续'))
      copy.appendChild(node('span', 'muted tiny', delivered ? '已发送到插件对话' : '已保存，可以再次发送给老师'))
      row.appendChild(copy)
      if (!delivered) {
        const retry = node('button', 'btn small ghost', '发给老师')
        retry.addEventListener('click', () => withBusy(retry, async () => {
          try {
            await deliverRequest(request, state.requestFiles.get(request.id) || [])
            showToast('已发送到插件对话')
          } catch (error) {
            showToast(`派发失败：${error.message}`)
          }
        }))
        row.appendChild(retry)
      }
      list.appendChild(row)
    }
  }

  function requestKindLabel(kind) {
    return { intake: '学习需求', question: '举手提问', reexplain: '换个讲法', correction: '核对讲解', check_item: '核对题目' }[kind] || '学习请求'
  }

  function renderCourses() {
    const grid = $('#course-grid')
    if (!grid) return
    clear(grid)
    const search = ($('#course-search')?.value || '').trim().toLowerCase()
    const filter = state.courseFilter || 'all'
    $all('[data-course-filter]').forEach((button) => button.classList.toggle('active', (button.dataset.courseFilter || 'all') === filter))
    const courses = state.courses.filter((course) => {
      const archived = course.archived || course.status === 'archived'
      if (filter === 'archived') { if (!archived) return false }
      else if (archived) return false
      if (filter === 'active' && course.status === 'ready' && courseProgressPercent(course) >= 100) return false
      if (filter === 'done' && !(course.status === 'ready' && courseProgressPercent(course) >= 100)) return false
      if (!search) return true
      return [course.title, course.subtitle, course.summary, course.goal, ...(course.units || []).map((unit) => unit.title)]
        .join(' ').toLowerCase().includes(search)
    })
    if (!courses.length) {
      const empty = node('div', 'aha-empty')
      empty.appendChild(node('strong', '', search ? '没有找到匹配课程' : '课程库还是空的'))
      empty.appendChild(node('p', '', search ? '换个关键词试试。' : '回首页写下学习目标，老师会先访谈，再生成可确认的课程蓝图。'))
      grid.appendChild(empty)
      return
    }
    for (const course of courses) {
      const card = node('article', 'course-card aha-card aha-courseCard')
      card.dataset.click = 'true'
      card.addEventListener('click', (event) => { if (!event.target.closest?.('button,a,input,select')) withBusy(null, () => openCourse(course.id)) })
      const top = node('div', 'course-card-top aha-courseHead')
      top.appendChild(node('span', 'course-emoji aha-courseEmoji', courseEmoji(course)))
      const copy = node('div', 'course-card-copy')
      const h2 = node('h2', 'aha-cardTitle aha-courseTitle', course.title); h2.title = course.title
      copy.appendChild(h2)
      if (course.subtitle) { const sub = node('p', 'course-subtitle aha-courseSub', course.subtitle); sub.title = course.subtitle; copy.appendChild(sub) }
      top.appendChild(copy)
      card.appendChild(top)
      if (course.summary) card.appendChild(node('p', 'course-summary aha-hint', course.summary))
      if (course.status === 'ready') {
        const pct = courseProgressPercent(course)
        const track = node('div', 'progress-track aha-progress')
        const fill = node('div', 'progress-fill'); fill.style.width = `${pct}%`; track.appendChild(fill); card.appendChild(track)
        const nextTitle = course.nextLessonTitle || (course.nextLessonId ? '下一讲待开始' : '')
        card.appendChild(node('div', 'course-meta aha-hint', `${course.completedLessons || 0}/${course.totalLessons || 0} 讲${nextTitle ? ` · 下一讲：${nextTitle}` : ''}`))
      } else {
        card.appendChild(node('p', 'aha-hint', course.status === 'intake' ? '草稿已保存。继续回答老师的针对性问题，即可生成蓝图。' : course.status === 'skeleton' ? '课程骨架已保存，可按单元逐步展开。' : '核对蓝图后确认开课。'))
      }
      const actions = node('div', 'card-actions aha-courseFoot')
      if (course.status === 'intake') {
        const open = node('button', 'aha-btn', '继续访谈'); open.type = 'button'; open.addEventListener('click', () => withBusy(open, () => openCourse(course.id))); actions.appendChild(open)
      } else if (course.status === 'skeleton') {
        const expand = node('button', 'aha-btn', '继续展开'); expand.type = 'button'; expand.addEventListener('click', () => withBusy(expand, async () => { await openCourse(course.id); await expandSystemCourse(course.id, 0); await refreshAll(); renderCourseDetail() })); actions.appendChild(expand)
      } else if (course.status === 'blueprint') {
        const open = node('button', 'aha-btn', '查看蓝图'); open.type = 'button'; open.addEventListener('click', () => withBusy(open, () => openCourse(course.id))); actions.appendChild(open)
      } else if (course.status === 'ready') {
        const next = node('button', 'aha-btn', '▶ 继续学习'); next.type = 'button'; next.addEventListener('click', () => withBusy(next, async () => { if (course.nextLessonId && course.nextLessonReady) return startLesson(course.nextLessonId); await openCourse(course.id) })); actions.appendChild(next)
      } else {
        const open = node('button', 'aha-btn', '打开课程'); open.type = 'button'; open.addEventListener('click', () => withBusy(open, () => openCourse(course.id))); actions.appendChild(open)
      }
      card.appendChild(actions)
      grid.appendChild(card)
    }
  }

  function courseStatusLabel(status) {
    return { intake: '待回答问题', skeleton: '课程骨架', blueprint: '待确认蓝图', draft: '蓝图草稿', ready: '可学习', archived: '已归档' }[status] || '课程'
  }

  async function openCourse(id) {
    const view = await call('teacher.course_get', { courseId: id })
    if (signal.aborted) return
    state.course = view
    state.courseProposal = null
    hideCourseEditor()
    if (view.status === 'intake' && view.intake?.questions?.length) {
      state.intake = {
        courseId: view.id, goal: view.goal || view.title, questions: view.intake.questions || [],
        answers: restoreIntakeAnswers(view), size: 'standard', timeline: 'balanced', weeklyMinutes: 180, deadline: '', busy: false,
      }
      $('#handoff-note').hidden = true
      switchView('home')
      renderIntake()
      setTimeout(() => $('#intake-section')?.scrollIntoView?.({ behavior: 'smooth', block: 'start' }), 30)
      return
    }
    state.courseTab = 'outline'
    renderCourseDetail()
    switchView('course')
  }

  function restoreIntakeAnswers(course) {
    const answers = course.intake?.answers || {}
    const restored = {}
    for (const [key, value] of Object.entries(answers)) {
      restored[key] = { choice: Array.isArray(value?.choice) ? value.choice : [], other: value?.other || '' }
    }
    return restored
  }

  function renderIntake() {
    const section = $('#intake-section')
    const card = $('#intake-card')
    if (!section || !card) return
    const intake = state.intake
    clear(card)
    section.hidden = !intake
    if (!intake) return
    intake.questions = Array.isArray(intake.questions) ? intake.questions : []
    if (intake.courseId && state.courses?.length) {
      const draft = state.courses.find((course) => course.id === intake.courseId)
      if (draft) {
        if (draft.status === 'intake' && draft.intake?.questions?.length && !intake.questions.length) intake.questions = draft.intake.questions
        intake.goal = draft.goal || draft.title || intake.goal
      }
    }
    const questions = intake.questions
    $('#intake-title').textContent = questions.length ? `先认识一下你 · ${clip(intake.goal, 29)}` : `正在为「${clip(intake.goal, 28)}」出访谈题`
    $('#intake-subtitle').textContent = questions.length ? '根据你的目标生成。选择最接近你的选项，也可以留空，或自己补充。' : '老师正在想最影响课程设计的问题，完成前先别离开太久…'
    if (!questions.length) {
      const loading = node('div', 'empty-inline')
      loading.innerHTML = '<span class="spinner"></span>正在准备针对学习目标的访谈题，请稍候…'
      card.appendChild(loading)
      renderIntakeSettings(card, intake, false)
      return
    }
    const progress = node('div', 'intake-progress')
    let answered = 0
    questions.forEach((question) => {
      const answer = intake.answers[question.id] || { choice: [], other: '' }
      const span = node('span', answer.choice?.length || answer.other ? 'done' : '')
      progress.appendChild(span)
      if (answer.choice?.length || answer.other) answered += 1
    })
    card.appendChild(progress)
    questions.forEach((question, index) => {
      const fieldset = node('section', 'intake-question')
      const title = node('h3')
      title.append(node('span', 'intake-number', index + 1), node('span', '', question.prompt || '你想怎样学习？'))
      fieldset.appendChild(title)
      fieldset.appendChild(node('p', 'intake-hint', question.multi ? '可多选，按你真实的偏好选。' : '单选；不确定可以留空，也可以写下自己的情况。'))
      const options = node('div', 'intake-options')
      const answer = intake.answers[question.id] || { choice: [], other: '' }
      for (const option of question.options || []) {
        const selected = answer.choice?.includes(option.id)
        const button = node('button', `intake-option${selected ? ' selected' : ''}`)
        button.type = 'button'
        button.setAttribute('role', question.multi ? 'checkbox' : 'radio')
        button.setAttribute('aria-checked', String(Boolean(selected)))
        button.appendChild(node('span', 'intake-check', selected ? '✓' : ''))
        const copy = node('span')
        copy.appendChild(node('strong', '', option.label))
        if (option.detail) copy.appendChild(node('small', '', option.detail))
        button.appendChild(copy)
        button.addEventListener('click', () => {
          const current = intake.answers[question.id] || { choice: [], other: '' }
          const choice = [...(current.choice || [])]
          const at = choice.indexOf(option.id)
          if (question.multi) {
            if (at >= 0) choice.splice(at, 1)
            else choice.push(option.id)
          } else {
            intake.answers[question.id] = { choice: at >= 0 ? [] : [option.id], other: current.other || '' }
            renderIntake()
            return
          }
          intake.answers[question.id] = { choice, other: current.other || '' }
          renderIntake()
        })
        options.appendChild(button)
      }
      fieldset.appendChild(options)
      const custom = document.createElement('input')
      custom.className = 'intake-custom'
      custom.type = 'text'
      custom.maxLength = 500
      custom.placeholder = '其他：写下你的情况（可选）'
      custom.value = answer.other || ''
      custom.setAttribute('aria-label', `第 ${index + 1} 题补充`)
      custom.addEventListener('input', () => {
        const current = intake.answers[question.id] || { choice: [], other: '' }
        intake.answers[question.id] = { ...current, other: custom.value }
        const marker = progress.children[index]
        if (marker) marker.classList.toggle('done', Boolean(current.choice?.length || custom.value.trim()))
      })
      fieldset.appendChild(custom)
      card.appendChild(fieldset)
    })
    renderIntakeSettings(card, intake, intake.busy)
    const actions = node('div', 'intake-actions')
    actions.appendChild(node('span', '', answered ? `已选择 ${answered}/${questions.length} 题，其余可留空` : '全部选填，自由表达你的真实目标'))
    const submit = node('button', 'btn primary', intake.busy ? '老师正在设计课程…' : '生成课程蓝图')
    submit.type = 'button'
    submit.disabled = Boolean(intake.busy)
    submit.addEventListener('click', () => withBusy(submit, () => submitIntakeBlueprint()))
    actions.appendChild(submit)
    card.appendChild(actions)
  }

  function renderIntakeSettings(parent, intake, disabled = false) {
    const settings = node('div', 'intake-settings')
    const select = (labelText, key, options) => {
      const label = document.createElement('label')
      label.appendChild(node('span', '', labelText))
      const control = document.createElement('select')
      control.disabled = disabled
      options.forEach(([value, text]) => {
        const option = document.createElement('option')
        option.value = value
        option.textContent = text
        option.selected = String(intake[key]) === value
        control.appendChild(option)
      })
      control.addEventListener('change', () => { intake[key] = control.value })
      label.appendChild(control)
      settings.appendChild(label)
    }
    select('课程规模', 'size', [['auto', '按目标决定'], ['short', '精简（3–8 讲）'], ['standard', '标准（10–20 讲）'], ['full', '完整（25–45 讲）'], ['system', '系统课（60–120 讲）']])
    select('学习节奏', 'timeline', [['intensive', '冲刺'], ['balanced', '稳步'], ['relaxed', '不设期限']])
    const weeklyLabel = document.createElement('label')
    weeklyLabel.appendChild(node('span', '', '每周可用时间（分钟）'))
    const weekly = document.createElement('input')
    weekly.type = 'number'
    weekly.min = '15'
    weekly.max = '10080'
    weekly.step = '15'
    weekly.value = String(intake.weeklyMinutes || 180)
    weekly.disabled = disabled
    weekly.addEventListener('change', () => { intake.weeklyMinutes = Math.max(15, Math.min(10080, Number(weekly.value) || 180)) })
    weeklyLabel.appendChild(weekly)
    settings.appendChild(weeklyLabel)
    const deadlineLabel = document.createElement('label')
    deadlineLabel.appendChild(node('span', '', '希望完成日期'))
    const deadline = document.createElement('input')
    deadline.type = 'date'
    deadline.value = intake.deadline || ''
    deadline.disabled = disabled
    deadline.addEventListener('change', () => { intake.deadline = deadline.value })
    deadlineLabel.appendChild(deadline)
    settings.appendChild(deadlineLabel)
    parent.appendChild(settings)
  }

  function selectedAnswers(answers) {
    const cleaned = {}
    for (const [key, value] of Object.entries(answers || {})) {
      const item = { choice: Array.isArray(value?.choice) ? value.choice : [], other: String(value?.other || '').trim() }
      if (item.choice.length || item.other) cleaned[key] = item
    }
    return cleaned
  }

  async function submitIntakeBlueprint() {
    const intake = state.intake
    if (!intake?.courseId || intake.busy) return
    const chosenSize = intake.size || 'auto'
    const isSystem = chosenSize === 'system'
    const skeletonKindLabel = isSystem ? '系统课骨架' : '课程骨架'
    // DSH's long-course flow is staged: one compact skeleton call followed by
    // one persisted model call per unit. This keeps each host request short,
    // shows live progress, and makes stop/resume lossless.
    intake.busy = true
    renderIntake()
    const controller = new AbortController()
    state.jobAbort = controller
    state.job = {
      id: `skeleton-${Date.now()}`, courseId: intake.courseId, kind: 'skeleton', status: 'running',
      phase: 'skeleton', done: 0, total: 1, label: `正在设计${skeletonKindLabel}`, partial: '', preview: null, startedAt: Date.now(), error: '', retryCount: 0, retryLimit: 2,
    }
    renderJobPanel()
    try {
      const skeletonPayload = {
        courseId: intake.courseId,
        answers: selectedAnswers(intake.answers),
        timeline: intake.timeline || 'balanced',
        size: chosenSize,
        weeklyMinutes: Number(intake.weeklyMinutes) || 180,
        deadline: intake.deadline || '',
      }
      const result = await retryTransientJob(async () => {
        const response = await call('teacher.craft_skeleton', skeletonPayload, {
          signal: controller.signal,
          onEvent: (event) => applyJobEvent(null, event),
        })
        if (response?.ok === false && isTransientJobError(new Error(response.error || ''))) throw new Error(response.error || '生成连接已中断')
        return response
      }, {
        attempts: 2,
        signal: controller.signal,
        onRetry: (attempt) => {
          state.job = { ...(state.job || {}), status: 'running', phase: 'retrying', retryCount: attempt, retryLimit: 2, error: '', label: `模型响应较慢，正在自动继续生成${skeletonKindLabel}（${attempt}/2）` }
          renderJobPanel()
        },
      })
      if (signal.aborted) return
      if (result?.job) state.job = { ...(state.job || {}), ...result.job, preview: result.job.preview || state.job?.preview }
      if (result?.course) state.course = result.course
      if (result?.ok === false) {
        intake.busy = false
        state.job = { ...(state.job || {}), ...(result.job || {}), status: 'failed', label: `${skeletonKindLabel}生成失败`, error: result.error || '' }
        renderJobPanel()
        showToast(result.error || `${skeletonKindLabel}没有生成成功，访谈答案已保存，可以重试。`)
        await refreshAll()
        renderIntake()
        return
      }
      state.intake = null
      renderIntake()
      state.courseTab = 'outline'
      state.courseProposal = null
      updateExpandingCourse(result, { keepRunning: true })
      const expanded = await expandSystemCourse(intake.courseId, 0)
      await refreshAll()
      if (state.course?.id === intake.courseId) {
        state.courseTab = 'outline'
        state.courseProposal = null
        renderCourseDetail()
        switchView('course')
      }
      if (expanded?.canceled) {
        showToast('已停止生成，已完成的单元已保存，可以随时继续。')
      } else if (expanded?.ok === false) {
        showToast(expanded.error || '骨架已保存，可稍后继续展开剩余的单元。')
      } else {
        showToast('课程蓝图已生成，请看大纲后确认开课。')
      }
    } catch (error) {
      if (signal.aborted) return
      if (controller.signal.aborted) {
        state.intake = state.intake || intake
        intake.busy = false
        state.job = { ...(state.job || {}), status: 'canceled', label: `已取消${skeletonKindLabel}，进度已保留`, error: '已停止生成' }
        renderJobPanel()
        renderIntake()
        return
      }
      state.job = { ...(state.job || {}), status: 'failed', label: '生成课程蓝图失败', error: error.message }
      renderJobPanel()
      showToast(`生成课程蓝图失败：${error.message}`)
      await refreshAll()
      if (state.course?.id === intake.courseId && state.course?.status !== 'intake') {
        state.courseTab = 'outline'
        renderCourseDetail()
        switchView('course')
      } else {
        intake.busy = false
        renderIntake()
      }
    } finally {
      if (state.jobAbort === controller) state.jobAbort = null
      intake.busy = false
    }
  }

  function renderCourseDetail() {
    const course = state.course
    if (!course) return
    if (course.status === 'intake') {
      hideCourseEditor()
      openCourse(course.id).catch((error) => showToast(error.message))
      return
    }
    if (!['outline', 'practice', 'sheets', 'projects', 'progress'].includes(state.courseTab)) state.courseTab = 'outline'
    const head = $('#course-detail-head')
    clear(head)
    const back = node('button', 'link-button', '← 我的课程')
    back.addEventListener('click', () => switchView('courses'))
    head.appendChild(back)
    const detailGrid = $('.course-detail-grid')
    const editorRow = $('#course-edit-entry')
    clear(editorRow)
    const editor = $('#course-editor')
    if (editor.parentElement !== detailGrid.parentElement) detailGrid.parentElement?.insertBefore(editor, detailGrid)
    if (course.status === 'blueprint' && state.courseProposal) {
      const banner = node('div', 'course-proposal-bar')
      banner.style.marginTop = '10px'
      const copy = node('div')
      copy.appendChild(node('strong', '', '正在预览修改提案 · 尚未应用'))
      copy.appendChild(node('span', '', '原课程没有被覆盖。确认后应用，或放弃后回到原蓝图。'))
      banner.appendChild(copy)
      const backToOriginal = node('button', 'btn small', '放弃并查看原蓝图'); backToOriginal.addEventListener('click', async () => { state.courseProposal = null; await openCourse(course.id) })
      banner.appendChild(backToOriginal); editorRow.appendChild(banner)
    } else if (course.status === 'skeleton') {
      const remaining = Math.max(0, (course.skeleton?.length || 0) - (course.units?.length || 0))
      const hint = node('p', 'muted tiny')
      hint.textContent = remaining > 0
        ? `已展开 ${course.units?.length || 0}/${course.skeleton?.length || 0} 个单元。可以随时离开，回来从这里继续。`
        : '骨架中的全部单元已展开，可以查看并确认蓝图。'
      editorRow.appendChild(hint)
    } else if (course.status === 'blueprint' || course.status === 'ready') {
      const fastEdit = node('button', 'link-button', '还想调整？一句话修改蓝图 →')
      fastEdit.style.marginTop = '8px'
      fastEdit.addEventListener('click', () => {
        $('#course-editor').hidden = false
        openCourseEditor()
        $('#course-editor').scrollIntoView?.({ behavior: 'smooth', block: 'center' })
      })
      editorRow.appendChild(fastEdit)
    }
    const hero = node('div', 'course-detail-hero')
    hero.appendChild(node('span', 'course-emoji xlarge', courseEmoji(course)))
    const copy = node('div', 'course-detail-copy')
    const heroEyebrow = course.status === 'ready' ? '已确认 · 课程蓝图' : course.status === 'skeleton' ? `课程骨架 · 已展开 ${course.units?.length || 0}/${course.skeleton?.length || 0} 单元` : '待确认 · 课程提案'
    copy.appendChild(node('p', 'eyebrow accent', heroEyebrow))
    copy.appendChild(node('h2', '', course.title))
    if (course.subtitle) copy.appendChild(node('h3', 'course-subtitle', course.subtitle))
    if (course.summary || course.goal) copy.appendChild(node('p', '', course.summary || course.goal))
    const progress = node('div', 'course-progress-line')
    if (course.status === 'skeleton') {
      progress.append(
        node('span', '', `${course.units?.length || 0}/${course.skeleton?.length || 0} 单元已展开`),
        node('span', '', `计划 ${course.skeleton?.reduce((sum, unit) => sum + (Number(unit.lessons) || 0), 0) || course.totalLessons || 0} 讲`),
        node('span', '', `项目 ${course.projects?.length || 0} 个`),
      )
    } else {
      progress.append(
        node('span', '', `${course.units?.length || 0} 单元`),
        node('span', '', `${course.totalLessons || 0} 讲`),
        node('span', '', `约 ${course.totalMinutes || 0} 分钟`),
        node('span', '', course.status === 'ready' ? `已学 ${course.completedLessons || 0} 讲` : `项目 ${course.projects?.length || 0} 个`),
      )
    }
    copy.appendChild(progress)
    hero.appendChild(copy)
    if (course.status === 'skeleton') {
      const remaining = Math.max(0, (course.skeleton?.length || 0) - (course.units?.length || 0))
      const expand = node('button', 'btn primary', remaining > 0 ? `继续展开剩余单元（${remaining}）` : '展开完成')
      expand.disabled = remaining <= 0
      expand.addEventListener('click', () => withBusy(expand, async () => {
        await expandSystemCourse(course.id, 0)
        await refreshAll()
        renderCourseDetail()
      }))
      hero.appendChild(expand)
    } else if (course.status === 'blueprint') {
      const confirm = node('button', 'btn primary', '确认，生成整门课')
      confirm.addEventListener('click', () => withBusy(confirm, () => confirmCourse(course)))
      hero.appendChild(confirm)
    } else if (course.nextLessonId || course.nextLessonTitle) {
      const action = node('button', 'btn primary', course.nextLessonReady ? '继续学习' : '准备下一讲')
      action.addEventListener('click', () => withBusy(action, async () => {
        if (course.nextLessonReady && course.nextLessonId) return startLesson(course.nextLessonId)
        const next = firstOutlineLesson(course, course.nextLessonId, course.nextLessonTitle)
        if (next) return prepareLesson(course, next)
        return showToast('先在大纲里选择要学的一讲')
      }))
      hero.appendChild(action)
    }
    head.appendChild(hero)
    const tabs = node('nav', 'course-tabs')
    tabs.setAttribute('aria-label', '课程内容')
    ;[['outline', '大纲'], ['practice', '练习、测验与闪卡'], ['sheets', '速查表'], ['projects', '项目'], ['progress', '进度']].forEach(([key, label]) => {
      const tab = node('button', `course-tab${state.courseTab === key ? ' active' : ''}`, label)
      tab.type = 'button'
      tab.dataset.courseTab = key
      tab.setAttribute('aria-selected', String(state.courseTab === key))
      tab.addEventListener('click', () => { state.courseTab = key; hideCourseEditor(); renderCourseDetail() })
      tabs.appendChild(tab)
    })
    head.appendChild(tabs)
    $('.course-detail-grid').classList.toggle('is-hidden', state.courseTab !== 'outline')
    renderCourseOutline(course)
    const materials = $('#course-materials')
    clear(materials)
    if (!course.materials?.length) materials.appendChild(node('p', 'muted tiny', '还没有附资料。老师的蓝图只基于你的目标和访谈回答；需要新增资料时可以编辑课程。'))
    for (const material of course.materials || []) materials.appendChild(materialRow(material, course))
    const settings = $('#course-settings')
    clear(settings)
    const settingMap = {
      timeline: { intensive: '冲刺', balanced: '稳步', relaxed: '不设期限' },
      size: { auto: '按目标决定', short: '精简（3–8 讲）', standard: '标准（10–20 讲）', full: '完整（25–45 讲）', system: '系统课（60–120 讲）' },
      level: { beginner: '入门', intermediate: '进阶', advanced: '高阶' },
    }
    settings.append(
      metaRow('节奏', settingMap.timeline[course.settings?.timeline] || course.settings?.timeline || '稳步'),
      metaRow('课程规模', settingMap.size[course.settings?.size] || course.settings?.size || '按目标决定'),
      metaRow('每周时间', `${course.settings?.weeklyMinutes || 120} 分钟`),
      metaRow('学习日', (course.settings?.studyDays || []).map((day) => ['日', '一', '二', '三', '四', '五', '六'][day]).join('、')),
    )
    if (course.level) settings.appendChild(metaRow('基础级别', settingMap.level[course.level] || course.level))
    if (course.settings?.deadline) settings.appendChild(metaRow('截止日期', course.settings.deadline))
    if (state.view === 'course' && state.job) renderJobPanel($('#course-job-panel'))
  }

  function metaRow(label, value) {
    const row = node('div', 'meta-row')
    row.append(node('span', '', label), node('strong', '', value))
    return row
  }

  function firstOutlineLesson(course, lessonId, title) {
    for (const unit of course.units || []) {
      for (const lecture of unit.lectures || []) {
        for (const item of lecture.lessons || []) {
          if ((lessonId && (item.lessonId === lessonId || item.id === lessonId)) || (!lessonId && title && item.title === title)) return item
        }
      }
    }
    for (const unit of course.units || []) for (const lecture of unit.lectures || []) if (lecture.lessons?.length) return lecture.lessons[0]
    return null
  }

  function courseLessonIds(course) {
    const ids = new Set()
    for (const unit of course?.units || []) for (const lecture of unit.lectures || []) for (const item of lecture.lessons || []) if (item.lessonId) ids.add(item.lessonId)
    return ids
  }

  function courseConcepts(course) {
    const seen = new Map()
    for (const unit of course?.units || []) for (const lecture of unit.lectures || []) for (const item of lecture.lessons || []) {
      for (const concept of item.concepts || []) {
        if (!concept.id || seen.has(concept.id)) continue
        seen.set(concept.id, { ...concept, lessonId: item.lessonId || item.id, lessonTitle: item.title })
      }
    }
    return [...seen.values()]
  }

  function hideCourseEditor() {
    const editor = $('#course-editor')
    editor.hidden = true
    clear(editor)
    state.courseProposal = null
  }

  function openCourseEditor(field = null) {
    if (!state.course || !['blueprint', 'ready'].includes(state.course.status)) return
    const editor = $('#course-editor')
    editor.hidden = false
    clear(editor)
    const card = node('div', 'editor-card')
    card.appendChild(node('h3', '', '一句话修改蓝图'))
    card.appendChild(node('p', 'muted tiny', '每次会先生成一份新提案。已开课程确认后才会写回，旧讲次仍保留，随堂检查与错题不受影响。'))
    const row = node('div', 'editor-row')
    const quickLabel = document.createElement('label')
    quickLabel.appendChild(node('span', '', '快速选择'))
    const quick = document.createElement('select')
    ;[['', '选择示例…'], ['quick', '精简紧凑一些'], ['foundation', '加强基础并放慢推导'], ['project', '增加动手项目'], ['focus', '缩短内容并聚焦最想学的主题']].forEach(([value, text]) => {
      const option = document.createElement('option'); option.value = value; option.textContent = text; quick.appendChild(option)
    })
    quickLabel.appendChild(quick); row.appendChild(quickLabel)
    const textLabel = document.createElement('label')
    textLabel.appendChild(node('span', '', '修改意见（一句话）'))
    const text = document.createElement('input')
    text.type = 'text'; text.maxLength = 1000; text.placeholder = '例如：加强基础和直觉，少一点推导'
    textLabel.appendChild(text); row.appendChild(textLabel)
    card.appendChild(row)
    const actions = node('div', 'editor-actions')
    const cancel = node('button', 'btn small ghost', '收起'); cancel.type = 'button'; cancel.addEventListener('click', hideCourseEditor)
    const propose = node('button', 'btn small primary', '生成修改提案'); propose.type = 'button'
    propose.addEventListener('click', () => withBusy(propose, async () => {
      const request = text.value.trim() || ({ '': '', quick: '把当前蓝图调整得紧凑一些，但保留完整先修链和必要例题。', foundation: '加强基础和直觉，拆慢难点的推导，并减少跳跃。', project: '增加一个贴近学习目标的动手项目，补充里程碑与评分标准。', focus: '缩短内容并聚焦学习者最想学的主题，把相关前置讲清楚，去掉非必要的支线。' }[quick.value] || '')
      if (!request) return showToast('先写一句你想怎样修改')
      const result = await runDurableJob('teacher.blueprint_revise', { courseId: state.course.id, instruction: request }, { doneLabel: '修改提案已生成' })
      if (signal.aborted || !result) return
      if (!result?.ok) return showToast(result?.error || '修改提案没有生成，请稍后重试')
      state.courseProposal = result
      state.course = result.course || state.course
      renderCourseDetail()
      showToast('新蓝图提案已生成，请查看并确认或放弃。')
    }))
    actions.append(cancel, propose); card.appendChild(actions)
    editor.appendChild(card)
  }

  async function confirmCourse(course) {
    if (!course || !['blueprint', 'ready'].includes(course.status)) return
    const payload = {
      id: course.id, title: course.title, subtitle: course.subtitle || '', emoji: course.emoji || '',
      summary: course.summary || '', goal: course.goal || '', language: course.language || 'zh-CN', level: course.level || '',
      status: 'ready', settings: {
        timeline: course.settings?.timeline || 'balanced', size: course.settings?.size || 'standard',
        weeklyMinutes: Number(course.settings?.weeklyMinutes) || 180,
        ...(course.settings?.deadline ? { deadline: course.settings.deadline } : {}),
        studyDays: Array.isArray(course.settings?.studyDays) ? course.settings.studyDays : [1, 2, 3, 4, 5, 6, 0],
      },
      units: (course.units || []).map((unit) => ({
        id: unit.id || '', title: unit.title, summary: unit.summary || '', objectives: unit.objectives || [],
        lectures: (unit.lectures || []).map((lecture) => ({
          id: lecture.id || '', title: lecture.title, summary: lecture.summary || '',
          lessons: (lecture.lessons || []).map((item) => ({
            id: item.id || '', title: item.title, summary: item.summary || '', objectives: item.objectives || [],
            concepts: (item.concepts || []).map((concept) => ({ id: concept.id || '', label: concept.label || concept.name || '' })),
            estimatedMinutes: Number(item.estimatedMinutes) || 15, kind: item.kind || 'lesson', depth: item.depth || '',
          })),
        })),
      })),
      intake: course.intake || null,
      sheets: (course.sheets || []).map((sheet) => ({
        id: sheet.id || '', unitId: sheet.unitId || '', title: sheet.title,
        sections: (sheet.sections || []).map((section) => ({ heading: section.heading, items: section.items || [] })),
      })),
      materials: (course.materials || []).map((material) => ({
        id: material.id || '', title: material.title, kind: material.kind || '', reference: material.reference || '',
        summary: material.summary || '', pages: Number(material.pages) || 0,
      })),
      projects: (course.projects || []).map((project) => ({
        id: project.id || '', title: project.title, kind: project.kind || '', brief: project.brief || '', skills: project.skills || [],
        milestones: (project.milestones || []).map((item) => ({ id: item.id || '', title: item.title, detail: item.detail || '' })),
        rubric: (project.rubric || []).map((item) => ({ id: item.id || '', criterion: item.criterion, points: item.points || 0, detail: item.detail || '' })),
        starterFiles: project.starterFiles || [], unitId: project.unitId || '',
      })),
      createdAt: course.createdAt || null, updatedAt: course.updatedAt || null,
    }
    const view = await call('teacher.course_update', { course: payload })
    if (signal.aborted) return
    state.courseProposal = null
    state.course = view
    state.courseTab = 'outline'
    hideCourseEditor()
    await refreshAll()
    if (state.course) renderCourseDetail()
    showToast('已确认开课。现在可以开始第一讲，或先做单元测验。')
  }

  function renderCourseOutline(course) {
    const container = $('#course-outline')
    clear(container)
    if (state.courseTab === 'outline') renderOutlineTab(container, course)
    else if (state.courseTab === 'practice') renderCoursePracticeTab(container, course)
    else if (state.courseTab === 'sheets') renderCourseSheetsTab(container, course)
    else if (state.courseTab === 'projects') renderCourseProjectsTab(container, course)
    else renderCourseProgressTab(container, course)
  }

  function renderOutlineTab(container, course) {
    if (course.goal) {
      const goal = node('section', 'panel')
      goal.appendChild(node('p', 'eyebrow', '你的学习目标'))
      goal.appendChild(node('p', 'unit-summary', course.goal))
      if (course.intake?.answers && Object.keys(course.intake.answers).length) {
        const answered = Object.values(course.intake.answers).filter((answer) => answer?.choice?.length || answer?.other).length
        goal.appendChild(node('p', 'muted tiny', `蓝图已参考你的 ${answered} 条访谈回答、每周 ${course.settings?.weeklyMinutes || 180} 分钟的时间预算。`))
      }
      container.appendChild(goal)
    }
    if (course.status === 'skeleton') {
      const skeleton = Array.isArray(course.skeleton) ? course.skeleton : []
      const expanded = course.units?.length || 0
      const bar = node('div', 'course-proposal-bar skeleton-bar')
      const copy = node('div')
      copy.appendChild(node('strong', '', `课程骨架已生成 · 已展开 ${expanded}/${skeleton.length} 个单元`))
      copy.appendChild(node('span', '', '每个单元单独生成并立即保存。你可以停下来，之后从下一个未完成单元继续，不需要重做整门课。'))
      bar.appendChild(copy)
      const actions = node('div', 'toolbar')
      const remaining = Math.max(0, skeleton.length - expanded)
      const expand = node('button', 'btn small primary', remaining > 0 ? `继续展开剩余单元（${remaining}）` : '全部单元已展开')
      expand.disabled = remaining <= 0
      expand.addEventListener('click', () => withBusy(expand, async () => {
        await expandSystemCourse(course.id, 0)
        await refreshAll()
        renderCourseDetail()
      }))
      actions.appendChild(expand); bar.appendChild(actions); container.appendChild(bar)
      const plan = node('section', 'panel skeleton-panel')
      plan.appendChild(node('h3', '', '完整课程骨架'))
      const list = node('ol', 'skeleton-list')
      skeleton.forEach((unit, index) => {
        const done = index < expanded
        const item = node('li', `skeleton-item${done ? ' done' : ''}`)
        item.appendChild(node('span', 'skeleton-index', done ? '✓' : String(index + 1)))
        const body = node('div', 'skeleton-body')
        body.appendChild(node('strong', '', unit.title || `单元 ${index + 1}`))
        if (unit.summary) body.appendChild(node('span', '', unit.summary))
        if (unit.points?.length) body.appendChild(node('small', '', `关键知识点：${unit.points.slice(0, 6).join('、')}`))
        item.appendChild(body)
        item.appendChild(node('span', `status-badge ${done ? 'ready' : 'skeleton'}`, done ? '已展开' : '待展开'))
        list.appendChild(item)
      })
      plan.appendChild(list); container.appendChild(plan)
    } else if (course.status === 'blueprint') {
      const skeleton = Array.isArray(course.skeleton) ? course.skeleton : []
      const expanded = course.units?.length || 0
      const systemComplete = skeleton.length > 0 && expanded >= skeleton.length
      const bar = node('div', 'course-proposal-bar')
      const copy = node('div')
      copy.appendChild(node('strong', '', systemComplete
        ? `系统课全部 ${expanded}/${skeleton.length} 个单元已展开`
        : '这份蓝图尚未确认'))
      copy.appendChild(node('span', '', systemComplete
        ? '课程骨架和每个单元的大纲都已保存。请核对讲次与项目，确认后开课。'
        : '确认会生成整门学习路径和项目评分标准；讲次仍按需备课，不会一次把整课都塞满。'))
      bar.appendChild(copy)
      const actions = node('div', 'toolbar')
      const edit = node('button', 'btn small', '一句话修改'); edit.addEventListener('click', () => openCourseEditor())
      const confirm = node('button', 'btn small primary', '确认，生成整门课'); confirm.addEventListener('click', () => withBusy(confirm, () => confirmCourse(course)))
      actions.append(edit, confirm); bar.appendChild(actions); container.appendChild(bar)
    } else if (course.nextLessonTitle) {
      const bar = node('div', 'course-next-card')
      const copy = node('div')
      copy.appendChild(node('strong', '', course.nextLessonReady ? `下一步：继续《${course.nextLessonTitle}》` : `下一步：为《${course.nextLessonTitle}》备课`))
      copy.appendChild(node('span', '', course.nextLessonReady ? '在黑板边讲边写，随堂检查会记录到错题本和掌握度。' : '只准备你点开的这一讲；备课可稍候，失败后也可重试。'))
      bar.appendChild(copy)
      const action = node('button', 'btn small primary', course.nextLessonReady ? '继续学习' : '准备这一讲')
      action.addEventListener('click', () => withBusy(action, async () => {
        if (course.nextLessonReady && course.nextLessonId) return startLesson(course.nextLessonId)
        const next = firstOutlineLesson(course, course.nextLessonId, course.nextLessonTitle)
        if (next) return prepareLesson(course, next)
      }))
      bar.appendChild(action); container.appendChild(bar)
    }
    if (state.courseProposal) {
      const bar = node('div', 'course-proposal-bar')
      const copy = node('div')
      copy.appendChild(node('strong', '', '新提案已生成，尚未应用'))
      copy.appendChild(node('span', '', state.courseProposal.summary || '请核对标题、讲次和项目是否符合你的要求。'))
      bar.appendChild(copy)
      const actions = node('div', 'toolbar')
      const reject = node('button', 'btn small', '放弃提案'); reject.addEventListener('click', async () => {
        state.courseProposal = null
        await openCourse(course.id)
      })
      const apply = node('button', 'btn small primary', '应用此提案'); apply.addEventListener('click', () => withBusy(apply, async () => {
        const result = await call('teacher.blueprint_apply', { courseId: course.id })
        if (signal.aborted) return
        if (!result?.ok) return showToast(result?.error || '应用提案失败')
        state.courseProposal = null
        state.course = result.course || await call('teacher.course_get', { courseId: course.id })
        await refreshAll()
        renderCourseDetail()
        showToast('已应用新蓝图')
      }))
      actions.append(reject, apply); bar.appendChild(actions); container.appendChild(bar)
    }
    if (!(course.units || []).length) {
      container.appendChild(node('p', 'empty-inline', course.status === 'skeleton' ? '完整课程骨架已保存。点击“继续展开”后，老师会逐个单元生成讲次大纲。' : '这份提案还没有单元。可以先修改蓝图，或让老师重新生成。'))
      return
    }
    for (const unit of course.units || []) {
      const unitCard = node('section', 'panel unit-card')
      const titleRow = node('div', 'unit-title-row')
      titleRow.appendChild(node('h3', '', unit.title))
      if (unit.objectives?.length) titleRow.appendChild(node('span', 'muted tiny', `${unit.objectives.length} 个单元目标`))
      unitCard.appendChild(titleRow)
      if (unit.summary) unitCard.appendChild(node('p', 'unit-summary', unit.summary))
      if (unit.objectives?.length) {
        const goalList = node('ul', 'objectives'); unit.objectives.forEach((item) => goalList.appendChild(node('li', '', item)))
        unitCard.appendChild(goalList)
      }
      const learning = node('div', 'unit-learning-row')
      learning.appendChild(node('small', '', `${countUnitLessons(unit)} 讲 · 单元测验与闪卡可随时生成`))
      const tools = node('div', 'toolbar')
      const quiz = node('button', 'btn small', '单元测验'); quiz.addEventListener('click', () => withBusy(quiz, () => generateUnitPractice(course, unit, 'quiz')))
      const deck = node('button', 'btn small', '单元闪卡'); deck.addEventListener('click', () => withBusy(deck, () => generateUnitDeck(course, unit)))
      tools.append(quiz, deck); learning.appendChild(tools); unitCard.appendChild(learning)
      for (const lecture of unit.lectures || []) {
        const lectureBlock = node('div', 'lecture-block')
        lectureBlock.appendChild(node('h3', '', lecture.title))
        if (lecture.summary) lectureBlock.appendChild(node('p', 'muted tiny', lecture.summary))
        for (const item of lecture.lessons || []) {
          const row = node('div', `lesson-row ${item.status || 'new'}`)
          const stateIcon = node('span', 'lesson-state', item.status === 'completed' ? '✓' : item.status === 'learning' ? '▶' : '○')
          const copy = node('div', 'lesson-copy')
          copy.appendChild(node('strong', '', item.title))
          const details = [item.estimatedMinutes ? `${item.estimatedMinutes} 分钟` : '', item.depth ? depthLabel(item.depth) : '', item.kind === 'remedial' ? '巩固课' : '', item.available ? (item.status === 'completed' ? '已学' : item.status === 'learning' ? '学习中' : '已备课') : (course.status === 'ready' ? '按需备课' : '确认后可备课')].filter(Boolean)
          if (item.summary) copy.appendChild(node('span', '', item.summary))
          if (details.length) copy.appendChild(node('span', '', details.join(' · ')))
          if (item.concepts?.length) {
            const concepts = node('div', 'concept-pills')
            item.concepts.forEach((concept) => concepts.appendChild(node('span', 'concept-pill', concept.label)))
            copy.appendChild(concepts)
          }
          row.append(stateIcon, copy)
          const action = node('button', 'btn small ghost')
          if (course.status === 'blueprint') {
            action.textContent = '待确认'; action.disabled = true
          } else if (item.lessonId && item.available) {
            action.textContent = item.status === 'learning' ? '继续' : item.status === 'completed' ? '复习' : '开始'
            action.addEventListener('click', () => withBusy(action, () => startLesson(item.lessonId)))
          } else {
            action.textContent = '准备这一讲'
            action.addEventListener('click', () => withBusy(action, () => prepareLesson(course, item)))
          }
          row.appendChild(action)
          lectureBlock.appendChild(row)
        }
        unitCard.appendChild(lectureBlock)
      }
      container.appendChild(unitCard)
    }
  }
  function depthLabel(value) {
    return { intuition: '直观理解', definition: '定义概念', derivation: '推导证明', application: '动手应用', extension: '深入拓展' }[value] || value
  }

  async function prepareLesson(course, item) {
    if (!course || course.status !== 'ready' || !item) return showToast('先确认课程蓝图')
    const outlineLessonId = item.id || ''
    if (!outlineLessonId) return showToast('这一讲缺少大纲 ID，无法备课')
    try {
      const result = await runDurableJob('teacher.lesson_generate', {
        courseId: course.id, outlineLessonId,
        idempotencyKey: `lesson-${course.id}-${outlineLessonId}-${newId('attempt')}`,
      }, { doneLabel: '这一讲已备好' })
      if (signal.aborted || !result) return
      if (result && result.ok === false) return showToast(result.error || '这一讲暂时没有生成成功，可以重试。')
      if (!result?.id) return showToast('老师没有返回可播放的讲次，请重试。')
      await refreshAll()
      await startLesson(result.id)
      showToast('这一讲已备好，开始吧。')
    } catch (error) {
      showToast(`备课失败：${error.message}`)
    }
  }

  async function generateUnitPractice(course, unit, mode = 'quiz', lesson = null, focus = '', count = null, conceptIds = null) {
    if (!course || course.status !== 'ready') return showToast('先确认课程蓝图，再生成练习')
    const quantity = count || (lesson ? 5 : 10)
    const key = `practice-${course.id}-${lesson ? 'lesson-' + lesson.id : 'unit-' + unit.id}-${mode}-${focus ? conceptIds?.[0] || 'focus' : 'all'}-n${quantity}-${newId('attempt')}`
    const params = { courseId: course.id, count: quantity, mode, idempotencyKey: key }
    if (lesson) params.lessonId = lesson.lessonId || lesson.id
    else params.unitId = unit?.id || ''
    if (focus) params.focus = focus
    if (conceptIds?.length) params.conceptIds = conceptIds
    try {
      const result = await runDurableJob('teacher.practice_generate', params, { doneLabel: lesson ? '短练已备好' : '单元测验已生成' })
      if (signal.aborted || !result) return
      if (result?.ok === false) return showToast(result.error || '练习没有生成成功，可以重试。')
      if (!result?.id) return showToast('老师没有返回可用的练习集，请重试。')
      await refreshAll()
      await startPractice(result.id)
      showToast(lesson ? '短练已准备好，开始吧。' : '单元测验已生成，共 10 题。')
    } catch (error) {
      showToast(`命题失败：${error.message}`)
    }
  }

  async function generateUnitDeck(course, unit) {
    if (!course || course.status !== 'ready') return showToast('先确认课程蓝图，再生成闪卡')
    const key = `deck-${course.id}-${unit.id}-${newId('attempt')}`
    try {
      const result = await runDurableJob('teacher.flashcard_generate', { courseId: course.id, unitId: unit.id, count: 20, idempotencyKey: key }, { doneLabel: '单元闪卡已生成' })
      if (signal.aborted || !result) return
      if (result?.ok === false) return showToast(result.error || '闪卡没有生成成功，可以重试。')
      if (!(result?.cards?.length || result?.count)) return showToast('老师没有返回闪卡，请重试。')
      await refreshAll()
      switchView('practice')
      showToast(`「${unit.title}」的复习闪卡已准备好。`)
    } catch (error) {
      showToast(`闪卡生成失败：${error.message}`)
    }
  }

  function renderCoursePracticeTab(container, course) {
    const ready = course.status === 'ready'
    const ids = courseLessonIds(course)
    const dashboardMistakes = state.dashboard?.mistakes || state.mistakes || []
    const mistakes = dashboardMistakes.filter((item) => !item.resolvedAt && ids.has(item.lessonId))
    const book = node('section', 'mistake-book')
    const bookHead = node('div', 'panel-heading')
    bookHead.appendChild(node('h3', '', '错题本'))
    if (mistakes.length) {
      const due = mistakes.filter(isMistakeDue)
      const review = node('button', 'btn small', '开始复习')
      review.disabled = !due.length
      review.addEventListener('click', () => {
        const next = due[0]
        if (next) withBusy(review, () => startFromCheck(next.lessonId, next.checkId))
      })
      bookHead.appendChild(review)
    }
    book.appendChild(bookHead)
    if (!mistakes.length) book.appendChild(node('p', 'muted tiny', '还没有错题。课堂检查或练习答错后，会在这里按间隔安排回练。'))
    for (const mistake of mistakes) {
      const row = node('div', 'lesson-row')
      const copy = node('div', 'lesson-copy')
      copy.appendChild(node('strong', '', mistake.lessonTitle || '课堂错题'))
      if (mistake.prompt) copy.appendChild(node('span', '', clip(mistake.prompt, 115)))
      row.appendChild(copy)
      const status = isMistakeDue(mistake) ? '去白板讲这题' : '明天回练'
      const action = node('button', 'btn small ghost', status)
      action.disabled = !isMistakeDue(mistake)
      action.addEventListener('click', () => withBusy(action, () => startFromCheck(mistake.lessonId, mistake.checkId)))
      row.appendChild(action); book.appendChild(row)
    }
    container.appendChild(book)
    for (const unit of course.units || []) {
      const panel = node('section', 'panel')
      const heading = node('div', 'unit-title-row')
      heading.appendChild(node('h3', '', unit.title))
      const tools = node('div', 'toolbar')
      const quiz = node('button', 'btn small primary', '单元测验'); quiz.disabled = !ready
      quiz.addEventListener('click', () => withBusy(quiz, () => generateUnitPractice(course, unit, 'quiz')))
      const deck = node('button', 'btn small', '单元闪卡'); deck.disabled = !ready
      deck.addEventListener('click', () => withBusy(deck, () => generateUnitDeck(course, unit)))
      tools.append(quiz, deck); heading.appendChild(tools); panel.appendChild(heading)
      if (!ready) panel.appendChild(node('p', 'empty-inline', '确认蓝图后即可生成单元测验与闪卡。'))
      for (const lecture of unit.lectures || []) {
        for (const item of lecture.lessons || []) {
          const row = node('div', 'lesson-row')
          const copy = node('div', 'lesson-copy')
          copy.appendChild(node('strong', '', item.title))
          copy.appendChild(node('span', '', item.summary || '练这一讲的核心概念与迁移应用'))
          if (item.concepts?.length) {
            const pills = node('div', 'concept-pills')
            for (const concept of item.concepts) {
              const pill = node('button', 'concept-pill', concept.label)
              pill.type = 'button'; pill.title = `专门练「${concept.label}」`
              pill.disabled = !ready
              pill.addEventListener('click', () => withBusy(pill, () => generateUnitPractice(course, unit, 'drill', item, concept.label, 5, [concept.id])))
              pills.appendChild(pill)
            }
            copy.appendChild(pills)
          }
          const action = node('button', 'btn small', '练这讲'); action.disabled = !ready
          action.addEventListener('click', () => withBusy(action, () => generateUnitPractice(course, unit, 'drill', item, '', 5)))
          row.append(copy, action); panel.appendChild(row)
        }
      }
      container.appendChild(panel)
    }
  }

  function renderCourseSheetsTab(container, course) {
    for (const unit of course.units || []) {
      const sheet = (course.sheets || []).find((item) => item.unitId === unit.id)
      if (sheet) {
        const card = node('article', 'sheet-card')
        card.appendChild(node('p', 'eyebrow', `速查表 · ${unit.title}`))
        card.appendChild(node('h3', '', sheet.title || unit.title))
        for (const section of sheet.sections || []) {
          const block = node('section', 'sheet-section')
          block.appendChild(node('h4', '', section.heading))
          const list = document.createElement('ul')
          ;(section.items || []).forEach((line) => { const li = document.createElement('li'); appendRich(li, line); list.appendChild(li) })
          block.appendChild(list); card.appendChild(block)
        }
        const print = node('button', 'btn small', '打印这一页'); print.addEventListener('click', () => globalThis.print?.()); card.appendChild(print)
        container.appendChild(card)
      } else {
        const card = node('section', 'panel')
        card.appendChild(node('h3', '', unit.title))
        card.appendChild(node('p', 'unit-summary', unit.summary || '按这个单元的核心公式、易错点和例子整理。'))
        const action = node('button', 'btn small primary', course.status === 'blueprint' ? '确认后生成速查表' : '生成速查表')
        action.disabled = course.status !== 'ready'
        action.addEventListener('click', () => withBusy(action, async () => {
          const result = await runDurableJob('teacher.sheet_create', { courseId: course.id, unitId: unit.id }, { doneLabel: '速查表已生成' })
          if (signal.aborted || !result) return
          if (result?.course) state.course = result.course
          if (!result?.ok) return showToast(result?.error || '速查表没有生成成功，可以重试。')
          await refreshAll()
          renderCourseDetail()
          showToast('速查表已生成。')
        }))
        card.appendChild(action); container.appendChild(card)
      }
    }
  }

  function renderCourseProjectsTab(container, course) {
    if (!(course.projects || []).length) {
      container.appendChild(node('p', 'empty-inline', course.status === 'ready' ? '这门课的蓝图还没有实战项目。可以在蓝图修改里要求增加动手项目。' : '确认课程后会生成项目的详细要求与评分标准。'))
      return
    }
    for (const project of course.projects || []) {
      const card = node('article', 'project-card')
      const top = node('div', 'project-top')
      const copy = node('div'); copy.appendChild(node('h3', '', project.title))
      copy.appendChild(node('span', 'muted tiny', project.unitTitle ? `应用单元：${project.unitTitle}` : '综合实践'))
      top.appendChild(copy); top.appendChild(node('span', 'status-badge ready', project.kind || '项目'))
      card.appendChild(top)
      if (project.brief) card.appendChild(node('p', 'project-brief', project.brief))
      if (project.skills?.length) {
        const skills = node('div', 'skills'); project.skills.forEach((skill) => skills.appendChild(node('span', '', skill))); card.appendChild(skills)
      }
      const grid = node('div', 'project-grid')
      const milestones = node('section', 'project-block'); milestones.appendChild(node('h4', '', '里程碑'))
      const ol = document.createElement('ol')
      ;(project.milestones || []).forEach((item) => { const li = document.createElement('li'); li.appendChild(node('strong', '', item.title)); if (item.detail) li.appendChild(node('span', '', ` · ${item.detail}`)); ol.appendChild(li) })
      milestones.appendChild(ol); grid.appendChild(milestones)
      const rubric = node('section', 'project-block'); rubric.appendChild(node('h4', '', '评分标准'))
      const ul = document.createElement('ul')
      ;(project.rubric || []).forEach((item) => { const li = document.createElement('li'); li.appendChild(node('strong', '', `${item.criterion} · ${item.points || 0} 分`)); if (item.detail) li.appendChild(node('span', '', ` · ${item.detail}`)); ul.appendChild(li) })
      rubric.appendChild(ul); grid.appendChild(rubric); card.appendChild(grid)
      if (project.starterFiles?.length) {
        const files = node('div', 'concept-pills starter-files-row')
        files.style.flexWrap = 'wrap'
        files.style.marginBottom = '10px'
        project.starterFiles.forEach((file) => files.appendChild(node('span', 'concept-pill', file)))
        card.appendChild(files)
      }
      const open = node('button', 'btn small primary', '打开项目')
      open.type = 'button'
      open.addEventListener('click', () => withBusy(open, () => openProject(course.id, project.id)))
      card.appendChild(open)
      container.appendChild(card)
    }
  }

  function renderCourseProgressTab(container, course) {
    const concepts = courseConcepts(course)
    const states = new Map((state.dashboard?.mastery || []).map((item) => [item.conceptId, item]))
    const attempted = concepts.filter((concept) => states.get(concept.id)?.attempts > 0)
    const avg = attempted.length ? Math.round(attempted.reduce((sum, concept) => {
      const stateValue = states.get(concept.id); return sum + Math.round((stateValue.pKnown || 0) * 100)
    }, 0) / attempted.length) : 0
    const hero = node('section', 'progress-hero')
    const ring = node('div', 'progress-ring'); ring.style.setProperty('--percent', `${avg}%`)
    ring.appendChild(node('div', '', `${avg}%`)); hero.appendChild(ring)
    const copy = node('div')
    copy.appendChild(node('h3', '', '你的课程进度'))
    copy.appendChild(node('p', '', `讲次进度 ${course.completedLessons || 0}/${course.totalLessons || 0}，平均知识点掌握 ${avg}%。已练过 ${attempted.length}/${concepts.length} 个关键概念。`))
    hero.appendChild(copy); container.appendChild(hero)
    if (!concepts.length) {
      container.appendChild(node('p', 'empty-inline', '这份大纲还没有关键概念。确认蓝图或生成讲次后，会在这里追踪掌握情况。'))
      return
    }
    const table = node('section', 'mastery-table')
    const stages = { new: '未开始', weak: '薄弱', learning: '学习中', proficient: '熟练', mastered: '掌握' }
    for (const concept of concepts) {
      const record = states.get(concept.id)
      const value = record?.attempts ? Math.round((record.pKnown || 0) * 100) : 0
      const stage = !record?.attempts ? 'new' : value >= 90 ? 'mastered' : value >= 70 ? 'proficient' : value >= 40 ? 'learning' : 'weak'
      const row = node('div', 'mastery-row')
      const copy = node('div', 'mastery-copy')
      copy.appendChild(node('strong', '', concept.label))
      copy.appendChild(node('span', '', `${concept.lessonTitle} · ${stages[stage]}`))
      row.appendChild(copy)
      const pips = node('div', 'mastery-pips')
      const filled = Math.round(value / 20)
      for (let index = 0; index < 5; index += 1) pips.appendChild(node('i', index < filled ? 'on' : ''))
      row.appendChild(pips); row.appendChild(node('span', 'mastery-percent', `${value}%`))
      const drill = node('button', 'btn small ghost', '练这个知识点')
      drill.disabled = course.status !== 'ready'
      drill.addEventListener('click', () => withBusy(drill, async () => {
        const item = firstOutlineLesson(course, concept.lessonId, concept.lessonTitle)
        if (!item) return showToast('没有找到这个概念所属的讲次')
        const unit = (course.units || []).find((entry) => (entry.lectures || []).some((lecture) => (lecture.lessons || []).includes(item)))
        return generateUnitPractice(course, unit, 'drill', item, concept.label, 5, [concept.id])
      }))
      row.appendChild(drill); table.appendChild(row)
    }
    container.appendChild(table)
  }

  function countUnitLessons(unit) {
    return (unit.lectures || []).reduce((sum, lecture) => sum + (lecture.lessons?.length || 0), 0)
  }

  function renderPractice() {
    renderPracticeSets()
    renderFlashcards()
    renderMastery()
    const mistakes = (state.dashboard?.mistakes || []).filter((item) => !item.resolvedAt && isMistakeDue(item))
    $('#review-mistakes').disabled = mistakes.length === 0
  }

  function renderPracticeSets() {
    const list = $('#practice-list')
    clear(list)
    $('#practice-count').textContent = `${state.practices.length} 组`
    if (!state.practices.length) {
      list.appendChild(node('p', 'empty-inline', '还没有独立练习集。老师可以在讲完一课后通过 teacher.practice_create 写入。'))
      return
    }
    for (const entry of state.practices) {
      const set = entry.set
      const card = node('article', 'practice-card')
      const top = node('div', 'practice-card-top')
      const copy = node('div')
      copy.appendChild(node('strong', '', set.title))
      copy.appendChild(node('span', '', `${set.items.length} 题 · 已完成 ${entry.attempted || 0} 题`))
      top.appendChild(copy)
      top.appendChild(node('span', 'status-badge ready', entry.needsReview ? `${entry.needsReview} 题待复核` : `${entry.correct || 0} 题正确`))
      card.appendChild(top)
      const actions = node('div', 'card-actions')
      const start = node('button', 'btn small primary', entry.attempted ? '继续练习' : '开始练习')
      start.addEventListener('click', () => withBusy(start, () => startPractice(set.id)))
      actions.appendChild(start)
      card.appendChild(actions)
      list.appendChild(card)
    }
  }

  async function startPractice(setId) {
    const value = await call('teacher.practice_start', { setId })
    if (signal.aborted) return
    state.practiceSession = value
    state.practiceIndex = 0
    state.practiceChoice = null
    state.practiceConfidence = 'unsure'
    state.practiceHintsShown = 0
    state.practiceFeedback = ''
    state.practiceExplanation = ''
    renderPracticeRunner()
  }

  function renderPracticeRunner() {
    const runner = $('#practice-runner')
    const card = $('#practice-runner-card')
    clear(card)
    if (!state.practiceSession) {
      runner.hidden = true
      return
    }
    runner.hidden = false
    const set = state.practiceSession.set
    const item = set.items[state.practiceIndex]
    if (!item) {
      card.appendChild(node('p', 'eyebrow accent', '练习完成'))
      card.appendChild(node('h2', '', '这一组练习完成了'))
      const summary = node('p', 'runner-summary', '答案、掌握度证据和错题记录已经写入本机。简答题等待老师复核。')
      card.appendChild(summary)
      const actions = node('div', 'runner-actions')
      const close = node('button', 'btn primary', '回到练习')
      close.addEventListener('click', closePractice)
      const again = node('button', 'btn', '重做这一组')
      again.addEventListener('click', () => withBusy(again, () => startPractice(set.id)))
      actions.append(close, again)
      card.appendChild(actions)
      return
    }
    const head = node('div', 'runner-head')
    const headCopy = node('div')
    headCopy.appendChild(node('p', 'eyebrow accent', set.title))
    headCopy.appendChild(node('h2', '', `第 ${state.practiceIndex + 1} / ${set.items.length} 题`))
    head.appendChild(headCopy)
    const close = node('button', 'icon-button', '×')
    close.type = 'button'
    close.setAttribute('aria-label', '关闭练习')
    close.addEventListener('click', closePractice)
    head.appendChild(close)
    card.appendChild(head)
    const track = node('div', 'progress-track')
    const fill = node('div', 'progress-fill')
    fill.style.width = `${Math.round(state.practiceIndex / set.items.length * 100)}%`
    track.appendChild(fill)
    card.appendChild(track)
    const prompt = node('div', 'runner-prompt')
    appendRich(prompt, item.prompt)
    card.appendChild(prompt)
    const body = node('div', 'runner-body')
    if (item.kind === 'choice' || item.kind === 'multi') {
      const grid = node('div', 'choice-grid')
      if (item.kind === 'multi' && !Array.isArray(state.practiceChoice)) state.practiceChoice = []
      ;(item.options || []).forEach((option, index) => {
        const choice = node('button', 'choice')
        choice.type = 'button'
        choice.classList.toggle('selected', item.kind === 'multi' ? state.practiceChoice.includes(index) : state.practiceChoice === index)
        const optionCopy = node('span', 'choice-copy')
        appendOption(optionCopy, option)
        choice.append(node('span', 'choice-key', String.fromCharCode(65 + index)), optionCopy)
        choice.addEventListener('click', () => {
          if (item.kind === 'multi') {
            if (!Array.isArray(state.practiceChoice)) state.practiceChoice = []
            state.practiceChoice = state.practiceChoice.includes(index) ? state.practiceChoice.filter((v) => v !== index) : [...state.practiceChoice, index].sort((a, b) => a - b)
            grid.querySelectorAll('.choice').forEach((button, i) => button.classList.toggle('selected', state.practiceChoice.includes(i)))
          } else {
            state.practiceChoice = index
            grid.querySelectorAll('.choice').forEach((button) => button.classList.toggle('selected', button === choice))
          }
        })
        grid.appendChild(choice)
      })
      body.appendChild(grid)
    } else {
      const input = node(item.kind === 'number' || item.kind === 'blank' ? 'input' : 'textarea', `answer-input${item.kind === 'work' ? ' work' : ''}`)
      input.id = 'practice-answer'
      if (input instanceof HTMLInputElement) {
        input.type = 'text'
        if (item.kind === 'number') input.inputMode = 'decimal'
      } else input.rows = item.kind === 'work' ? 6 : 3
      input.placeholder = answerPlaceholder(item)
      body.appendChild(input)
    }
    const confidence = node('div', 'confidence-row')
    confidence.appendChild(node('span', '', '你对这个答案有多确定？'))
    ;[['sure', '很确定'], ['unsure', '有点犹豫'], ['guess', '猜的']].forEach(([value, label]) => {
      const button = node('button', 'confidence', label)
      button.type = 'button'
      button.classList.toggle('active', state.practiceConfidence === value)
      button.addEventListener('click', () => {
        state.practiceConfidence = value
        confidence.querySelectorAll('.confidence').forEach((item) => item.classList.toggle('active', item === button))
      })
      confidence.appendChild(button)
    })
    body.appendChild(confidence)
    if (item.hints?.length) {
      const hintButton = node('button', 'btn small ghost', state.practiceHintsShown ? `再看一条提示（${state.practiceHintsShown}/${item.hints.length}）` : '给我一点提示')
      hintButton.type = 'button'
      hintButton.disabled = state.practiceHintsShown >= item.hints.length
      hintButton.addEventListener('click', () => {
        state.practiceHintsShown = Math.min(item.hints.length, state.practiceHintsShown + 1)
        renderPracticeRunner()
      })
      body.appendChild(hintButton)
      if (state.practiceHintsShown) {
        const hints = node('div', 'hints')
        for (let index = 0; index < state.practiceHintsShown; index += 1) hints.appendChild(node('div', '', `提示 ${index + 1}：${item.hints[index]}`))
        body.appendChild(hints)
      }
    }
    if (state.practiceFeedback) {
      const feedback = node('div', `check-feedback${state.practiceFeedback.startsWith('回答正确') || state.practiceFeedback.startsWith('已保存') ? '' : ' wrong'}`)
      appendRich(feedback, state.practiceFeedback)
      body.appendChild(feedback)
    }
    if (state.practiceExplanation) {
      const explanationBox = node('div', 'check-explanation')
      explanationBox.appendChild(node('strong', '', '解析'))
      const explanationText = node('p')
      appendRich(explanationText, state.practiceExplanation)
      explanationBox.appendChild(explanationText)
      body.appendChild(explanationBox)
    }
    card.appendChild(body)
    const actions = node('div', 'runner-actions')
    const practiceNeedsReview = /待老师复核|等待老师复核/.test(state.practiceFeedback || '')
    const practiceCorrect = !practiceNeedsReview && !state.practiceFeedback?.includes('不对') && !state.practiceFeedback?.includes('再试') && !state.practiceFeedback?.includes('不正确')
    if (state.practiceFeedback) {
      const next = node('button', 'btn primary', state.practiceIndex + 1 >= set.items.length ? '完成练习' : '下一题')
      next.addEventListener('click', () => {
        state.practiceIndex += 1
        state.practiceChoice = null
        state.practiceConfidence = 'unsure'
        state.practiceHintsShown = 0
        state.practiceFeedback = ''
        state.practiceExplanation = ''
        renderPracticeRunner()
      })
      actions.appendChild(next)
      if (!practiceCorrect && !practiceNeedsReview) actions.appendChild(makePracticeRetry())
      else if (practiceNeedsReview) actions.appendChild(node('span', 'muted tiny', '等待老师复核后可继续。'))
    } else {
      const submit = node('button', 'btn primary', '提交答案')
      submit.addEventListener('click', () => withBusy(submit, () => submitPracticeAnswer(item)))
      actions.appendChild(submit)
    }
    card.appendChild(actions)
  }

  function makePracticeRetry() {
    const retry = node('button', 'btn', '再试一次')
    retry.addEventListener('click', () => { state.practiceFeedback = ''; state.practiceExplanation = ''; renderPracticeRunner() })
    return retry
  }

  function closePractice() {
    state.practiceSession = null
    $('#practice-runner').hidden = true
  }

  async function submitPracticeAnswer(item) {
    let answer
    if (item.kind === 'choice' || item.kind === 'multi') {
      if (item.kind === 'multi') {
        if (!Array.isArray(state.practiceChoice) || !state.practiceChoice.length) return showToast('至少选择一个答案')
      } else if (state.practiceChoice === null) return showToast('先选择一个答案')
      answer = state.practiceChoice
    } else {
      const input = $('#practice-answer')
      answer = input?.value?.trim() || ''
      if (!answer) {
        input?.focus()
        return showToast('先写出你的答案')
      }
    }
    const result = await call('teacher.practice_answer', {
      setId: state.practiceSession.set.id,
      itemId: item.id,
      answer,
      answerKey: newId('practice'),
      confidence: state.practiceConfidence,
      hintsUsed: state.practiceHintsShown,
    })
    if (signal.aborted) return
    const attempt = result.attempt
    if (attempt.needsReview) state.practiceFeedback = '已保存，等待老师复核。'
    else if (attempt.correct) state.practiceFeedback = attempt.feedback || '回答正确。'
    else state.practiceFeedback = attempt.feedback || '答案不太对，可以再试一次。'
    state.practiceExplanation = attempt.explanation || result.explanation || ''
    renderPracticeRunner()
    await refreshAll()
  }

  function renderFlashcards() {
    const container = $('#flashcard-session')
    clear(container)
    $('#flashcard-count').textContent = `${state.cards.length} 张`
    if (!state.cards.length) {
      container.appendChild(node('p', 'empty-inline', '现在没有到期闪卡。学完一个知识点后，老师可以创建复习卡。'))
      return
    }
    if (state.cardIndex >= state.cards.length) state.cardIndex = 0
    const card = state.cards[state.cardIndex]
    const block = node('div', 'flashcard')
    block.appendChild(node('span', 'flashcard-index', `${state.cardIndex + 1} / ${state.cards.length}`))
    const front = node('div', 'flashcard-face')
    appendRich(front, card.front)
    block.appendChild(front)
    if (state.cardRevealed) {
      const divider = node('div', 'flashcard-divider')
      block.appendChild(divider)
      const back = node('div', 'flashcard-back')
      appendRich(back, card.back)
      block.appendChild(back)
      const ratings = node('div', 'flashcard-ratings')
      ;[[0, '忘了'], [1, '困难'], [2, '记得'], [3, '简单']].forEach(([rating, label]) => {
        const button = node('button', `btn small${rating === 2 ? ' primary' : ''}`, label)
        button.addEventListener('click', () => withBusy(button, () => reviewFlashcard(card.id, rating)))
        ratings.appendChild(button)
      })
      block.appendChild(ratings)
    } else {
      const reveal = node('button', 'btn primary full', '显示答案')
      reveal.addEventListener('click', () => { state.cardRevealed = true; renderFlashcards() })
      block.appendChild(reveal)
    }
    container.appendChild(block)
  }

  async function reviewFlashcard(cardId, rating) {
    await call('teacher.flashcard_review', { cardId, rating })
    if (signal.aborted) return
    state.cardRevealed = false
    state.cardIndex = 0
    await refreshAll()
  }

  function renderMastery() {
    const list = $('#mastery-list')
    clear(list)
    const concepts = state.dashboard?.mastery || []
    $('#mastery-count').textContent = `${concepts.length} 个`
    if (!concepts.length) {
      list.appendChild(node('p', 'empty-inline', '完成课堂检查或独立练习后，这里会出现知识点掌握度。'))
      return
    }
    const labels = { new: '未开始', weak: '薄弱', learning: '学习中', proficient: '熟练', mastered: '掌握' }
    for (const concept of concepts) {
      const card = node('div', 'mastery-card')
      const top = node('div', 'mastery-card-top')
      top.appendChild(node('strong', '', concept.label || concept.conceptId))
      const value = concept.percent ?? Math.round((concept.pKnown || 0) * 100)
      top.appendChild(node('span', '', `${value}%`))
      card.appendChild(top)
      card.appendChild(node('small', '', labels[concept.stage] || concept.stage || '学习中'))
      const track = node('div', 'progress-track')
      const fill = node('div', 'progress-fill')
      fill.style.width = `${value}%`
      track.appendChild(fill)
      card.appendChild(track)
      list.appendChild(card)
    }
  }

  function planWeekdayName(day) {
    return ['周日','周一','周二','周三','周四','周五','周六'][day] || ''
  }

  function renderPlan() {
    const days = state.plan || []
    const meta = state.planMeta || {}
    const settings = meta.settings || { weeklyMinutes: 300, studyDays: [1,2,3,4,5,6,0] }
    const weekly = Number(settings.weeklyMinutes || 300)
    const weeklySelect = $('#plan-weekly')
    if (weeklySelect) {
      let exists = [...weeklySelect.options].some((opt) => Number(opt.value) === weekly)
      if (!exists) { const opt = document.createElement('option'); opt.value = String(weekly); opt.textContent = `${weekly} 分钟`; weeklySelect.appendChild(opt) }
      weeklySelect.value = String(weekly)
    }
    const todayDay = localDay(new Date())
    const confirmed = days.filter((d) => d.label !== '今天' && d.date >= todayDay).flatMap((d) => d.items || [])
    const dueReviewLine = $('#plan-review-line')
    if (dueReviewLine) {
      const count = (state.dashboard?.mistakes || []).filter((item) => !item.resolvedAt).length + (state.cards || []).length
      dueReviewLine.textContent = count ? `有 ${count} 项复习或错题等待处理` : '今天没有到期复习'
    }
    const startReview = $('#plan-start-review')
    if (startReview) {
      const count = (state.dashboard?.mistakes || []).filter((item) => !item.resolvedAt).length + (state.cards || []).length
      startReview.disabled = !count
      startReview.onclick = () => { if (count) switchView('practice') }
    }
    const daysBox = $('#plan-study-days')
    if (daysBox) {
      clear(daysBox)
      const activeDays = Array.isArray(settings.studyDays) ? settings.studyDays : [1,2,3,4,5,6,0]
      ;[1,2,3,4,5,6,0].forEach((day) => {
        const button = node('button', `aha-chip${activeDays.includes(day) ? ' active' : ''}`, planWeekdayName(day))
        button.type = 'button'; button.dataset.planDay = String(day)
        button.setAttribute('data-active', String(activeDays.includes(day)))
        button.addEventListener('click', () => button.classList.toggle('active'))
        daysBox.appendChild(button)
      })
    }

    const exams = meta.exams || []
    const examList = $('#plan-exam-list')
    if (examList) {
      clear(examList)
      if (!exams.length) examList.appendChild(node('p', 'aha-hint', '还没有考试。添加一个日期后，计划和复习提醒会把它算进去。'))
      exams.forEach((exam) => {
        const row = node('div', 'plan-exam-row aha-spread')
        const copy = node('span', '', `${exam.title} · ${exam.day}${exam.courseId ? ' · ' + ((state.courses || []).find((c) => c.id === exam.courseId)?.title || exam.courseId) : ''}`)
        const actions = node('span', 'aha-row')
        const prep = node('button', 'aha-btn small', '备考'); prep.type = 'button'
        prep.addEventListener('click', () => { state.exam = exam; switchView('exam') })
        const del = node('button', 'aha-btn small ghost', '删除'); del.type = 'button'; del.addEventListener('click', () => { if (!globalThis.confirm?.(`删除考试「${exam.title}」？考试准备和模拟卷会一并移除。`)) return; withBusy(del, async () => { const res = await call('teacher.plan_remove_exam', { id: exam.id }); if (res?.ok) await refreshAll() }) })
        actions.append(prep, del); row.append(copy, actions); examList.appendChild(row)
      })
    }
    const examCourse = $('#plan-exam-course')
    if (examCourse) {
      clear(examCourse)
      const none = document.createElement('option'); none.value = ''; none.textContent = '不限课程'; examCourse.appendChild(none)
      ;(state.courses || []).filter((c) => c.status === 'ready').forEach((course) => { const opt = document.createElement('option'); opt.value = course.id; opt.textContent = course.title; examCourse.appendChild(opt) })
    }
    const container = $('#plan-days')
    clear(container)
    if (!days.length) {
      container.appendChild(node('p', 'aha-empty', '还没有可排程的课程。'))
      return
    }
    const checked = meta.checkedItems || {}
    const selectedDate = state.planSelected || days[0]?.date || ''
    // Month calendar: weeks start on Monday, selected day drives the day list.
    const anchorDate = new Date(`${selectedDate}T00:00:00`)
    const year = anchorDate.getFullYear()
    const month = anchorDate.getMonth()
    const first = new Date(year, month, 1)
    const monthLen = new Date(year, month + 1, 0).getDate()
    const cells = [...Array((first.getDay() + 6) % 7).fill(null), ...Array.from({ length: monthLen }, (_, i) => `${year}-${String(month + 1).padStart(2, '0')}-${String(i + 1).padStart(2, '0')}`)]
    const byDay = new Map(days.map((entry) => [entry.date, entry]))
    const cal = node('section', 'aha-card plan-calendar')
    const calHead = node('div', 'aha-spread')
    const prev = node('button', 'aha-btn ghost small', '‹'); prev.type = 'button'; prev.setAttribute('aria-label', '上个月')
    const next = node('button', 'aha-btn ghost small', '›'); next.type = 'button'; next.setAttribute('aria-label', '下个月')
    const navMonth = (delta) => { const d = new Date(year, month + delta, 1); state.planSelected = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-01`; renderPlan() }
    prev.addEventListener('click', () => navMonth(-1)); next.addEventListener('click', () => navMonth(1))
    calHead.append(prev, node('b', '', `${year} 年 ${month + 1} 月`), next)
    cal.appendChild(calHead)
    const calGrid = node('div', 'aha-calGrid')
    ;[1,2,3,4,5,6,0].forEach((day) => calGrid.appendChild(node('span', 'aha-calHead', planWeekdayName(day))))
    cells.forEach((date) => {
      if (!date) { calGrid.appendChild(document.createElement('span')); return }
      const entry = byDay.get(date)
      const items = entry?.items || []
      const btn = node('button', `aha-calDay${date === selectedDate ? ' selected' : ''}`)
      btn.type = 'button'
      btn.dataset.today = date === todayDay ? 'true' : undefined
      btn.dataset.selected = date === selectedDate ? 'true' : undefined
      btn.dataset.past = date < todayDay ? 'true' : undefined
      btn.append(node('span', 'aha-calNum', Number(date.slice(8)) + (items.length && items.every((i) => i.checked) ? ' ✓' : '')))
      items.slice(0,3).forEach((item) => { const chip = node('span', 'aha-calItem', item.title); chip.dataset.kind = item.kind || 'lesson'; chip.dataset.checked = item.checked ? 'true' : undefined; btn.appendChild(chip) })
      if (items.length > 3) btn.appendChild(node('span', 'aha-calMore', `+${items.length - 3}`))
      btn.addEventListener('click', () => { state.planSelected = date; renderPlan() })
      calGrid.appendChild(btn)
    })
    cal.appendChild(calGrid); container.appendChild(cal)
    const selectedDay = byDay.get(selectedDate) || { date: selectedDate, label: selectedDate, minutes: 0, items: [] }
    const dayCard = node('section', 'aha-card plan-day-card')
    dayCard.appendChild(node('b', '', `${selectedDay.label === '今天' ? '今天 · ' : ''}${selectedDay.label || selectedDate} · ${selectedDay.minutes || 0} 分钟`))
    if (!selectedDay.items?.length) dayCard.appendChild(node('p', 'aha-hint', '这一天还没有安排。'))
    for (const item of selectedDay.items || []) {
      const key = `${selectedDay.date}:${item.kind}:${item.refId || item.lessonId || item.title}`
      const done = Boolean(checked[key])
      const row = node('div', `plan-item${done ? ' is-checked' : ''}`)
      const check = node('input', 'plan-check'); check.type = 'checkbox'; check.checked = done
      check.addEventListener('change', () => withBusy(null, async () => {
        const res = await call('teacher.plan_toggle_item', { key, checked: check.checked })
        if (res?.ok) { state.planMeta = { ...(state.planMeta || {}), checkedItems: res.checkedItems || {} }; renderPlan() }
      }))
      const marker = node('span', `schedule-marker ${item.kind}`)
      marker.textContent = item.kind === 'review' ? '↻' : item.kind === 'flashcards' ? '▣' : '▶'
      const copy = node('div', 'schedule-copy')
      copy.append(node('strong', '', item.title))
      if (item.courseTitle) copy.appendChild(node('span', '', item.courseTitle))
      const action = node('button', 'aha-btn small', item.kind === 'lesson' ? '打开' : '去复习')
      action.addEventListener('click', () => withBusy(action, async () => {
        if (item.kind === 'lesson' && item.lessonId && item.lessonReady) return startLesson(item.lessonId)
        if (item.kind === 'lesson' && item.courseId) return openCourse(item.courseId)
        return switchView('practice')
      }))
      row.append(check, marker, copy, node('span', 'schedule-minutes', `${item.minutes || 5} 分钟`), action)
      dayCard.appendChild(row)
    }
    container.appendChild(dayCard)
  }

  function metricTile(label, value, note) {
    const card = node('section', 'metric-card aha-card')
    card.append(node('span', 'aha-hint', label), node('strong', '', value), node('small', 'aha-hint', note))
    return card
  }

  function renderLibrary() {
    renderMaterials()
  }

  function materialRow(material, course) {
    const row = node('article', 'library-card')
    const top = node('div', 'library-card-top')
    top.appendChild(node('span', 'material-kind', (material.kind || 'source').toUpperCase()))
    if (material.pages) top.appendChild(node('span', 'muted tiny', `${material.pages} 页`))
    row.appendChild(top)
    row.appendChild(node('h3', '', material.title || material.reference || '未命名资料'))
    if (material.summary) row.appendChild(node('p', '', material.summary))
    const meta = node('div', 'course-meta')
    if (material.courseTitle || course?.title) meta.appendChild(node('span', '', material.courseTitle || course.title))
    if (material.lessonTitle) meta.appendChild(node('span', '', material.lessonTitle))
    if (material.reference) meta.appendChild(node('span', 'reference', clip(material.reference, 80)))
    row.appendChild(meta)
    return row
  }

  function renderProfile() {
    const profile = state.profile || {}
    const form = $('#profile-form')
    if (!form || !$('#profile-name')) return
    $('#profile-name').value = profile.displayName || profile.name || ''
    const listValue = (value) => Array.isArray(value) ? value.join('\n') : String(value || '')
    $('#profile-goals').value = listValue(profile.goals)
    $('#profile-strengths').value = listValue(profile.strengths)
    $('#profile-weaknesses').value = listValue(profile.weaknesses)
    const pref = profile.preferences
    $('#profile-preferences').value = Array.isArray(pref) ? pref.join('；') : String(pref?.style || pref || '')
    $('#profile-notes').value = listValue(profile.notes)
  }

  async function saveProfile() {
    const lines = (value) => value.split(/\r?\n/).map((item) => item.trim()).filter(Boolean)
    const profile = {
      displayName: $('#profile-name').value.trim(),
      goals: lines($('#profile-goals').value),
      preferences: lines($('#profile-preferences').value),
      strengths: lines($('#profile-strengths').value),
      weaknesses: lines($('#profile-weaknesses').value),
      notes: $('#profile-notes').value.trim(),
    }
    const saved = await call('teacher.profile_update', { profile })
    if (signal.aborted) return
    state.profile = saved
    renderProfile()
    showToast('学习画像已保存')
  }

  function currentGoalIndex(session) {
    const current = session?.currentStep
    if (!current) return (session?.lesson?.objectives || []).length
    return Math.max(0, Number(current.goal) || 0)
  }

  function stepOperations(step) {
    return Array.isArray(step?.ops) ? step.ops : []
  }

  // Canvas board camera (DSH's Board.jsx): drag to pan, ctrl/⌘+wheel or
  // buttons to zoom, double-click to fit the page. The camera is stored on
  // the board element so it survives innerHTML re-renders for playback.
  const boardCamera = { zoom: 1 }

  function renderBoardCameraButtons(boardHost) {
    const host = boardHost?.classList?.contains('board-shell') ? boardHost : (boardHost?.parentElement || boardHost)
    if (!host || !host.classList?.contains('board-shell')) return
    let bar = host.querySelector('.board-canvas-bar')
    if (!bar) {
      bar = node('div', 'board-canvas-bar')
      bar.title = '拖动平移 · Ctrl/⌘ + 滚轮缩放 · 双击适配页面'
      bar.setAttribute('role', 'toolbar')
      bar.setAttribute('aria-label', '白板画布工具')
      const zoomOut = node('button', '', '−'); zoomOut.type = 'button'; zoomOut.title = '缩小'; zoomOut.setAttribute('aria-label', '缩小')
      const zoomLabel = node('button', 'board-canvas-zoom', '100%'); zoomLabel.type = 'button'; zoomLabel.title = '重置缩放'
      const zoomIn = node('button', '', '+'); zoomIn.type = 'button'; zoomIn.title = '放大'; zoomIn.setAttribute('aria-label', '放大')
      const fit = node('button', '', '适配'); fit.type = 'button'; fit.title = '适配页面'
      bar.append(zoomOut, zoomLabel, zoomIn, fit)
      host.appendChild(bar)
      const world = () => host.querySelector('.aha-canvasWorld, .aha-boardScroll, .board-body')
      const apply = (zoom, panX, panY) => {
        boardCamera.zoom = Math.max(0.5, Math.min(2.5, zoom))
        const w = world(); if (!w) return
        w.style.transformOrigin = '0 0'
        w.style.transform = `translate(${panX}px, ${panY}px) scale(${boardCamera.zoom})`
        host.dataset.zoom = String(boardCamera.zoom)
        const label = bar.querySelector('.board-canvas-zoom'); if (label) label.textContent = `${Math.round(boardCamera.zoom * 100)}%`
        try { w.scrollLeft = 0; w.scrollTop = 0 } catch { /* ignore */ }
      }
      const reset = () => { boardCamera.zoom = 1; apply(1, 0, 0); host.classList.remove('is-panning') }
      zoomOut.addEventListener('click', () => { const stateNow = host.__pan || { x: 0, y: 0 }; apply(boardCamera.zoom / 1.15, stateNow.x, stateNow.y) })
      zoomIn.addEventListener('click', () => { const stateNow = host.__pan || { x: 0, y: 0 }; apply(boardCamera.zoom * 1.15, stateNow.x, stateNow.y) })
      zoomLabel.addEventListener('click', reset)
      fit.addEventListener('click', reset)
    }
  }

  function installBoardCamera(host) {
    if (!host || host.__cameraInstalled) return
    host.__cameraInstalled = true
    const world = () => host.querySelector('.aha-canvasWorld, .aha-boardScroll, .board-body')
    const apply = () => {
      const w = world(); if (!w) return
      const pan = host.__pan || { x: 0, y: 0 }
      w.style.transformOrigin = '0 0'
      w.style.transform = `translate(${pan.x}px, ${pan.y}px) scale(${boardCamera.zoom})`
      const label = host.querySelector('.board-canvas-zoom'); if (label) label.textContent = `${Math.round(boardCamera.zoom * 100)}%`
    }
    host.__cameraApply = apply
    host.addEventListener('wheel', (event) => {
      if (!(event.ctrlKey || event.metaKey)) return
      event.preventDefault()
      const next = Math.max(0.5, Math.min(2.5, boardCamera.zoom * (event.deltaY < 0 ? 1.12 : 1 / 1.12)))
      if (Math.abs(next - boardCamera.zoom) < 0.005) return
      boardCamera.zoom = next
      apply()
    }, { passive: false })
    host.addEventListener('pointerdown', (event) => {
      if (event.button !== 0 || event.target.closest?.('button,a,input,textarea,select,iframe,.board-canvas-bar')) return
      host.__drag = { x: event.clientX, y: event.clientY, pan: { ...(host.__pan || { x: 0, y: 0 }) } }
      host.classList.add('is-panning')
      try { host.setPointerCapture(event.pointerId) } catch { /* ignore */ }
    })
    host.addEventListener('pointermove', (event) => {
      if (!host.__drag) return
      const pan = { x: host.__drag.pan.x + event.clientX - host.__drag.x, y: host.__drag.pan.y + event.clientY - host.__drag.y }
      host.__pan = pan
      apply()
    })
    const endDrag = (event) => { if (!host.__drag) return; host.__drag = null; host.classList.remove('is-panning'); try { host.releasePointerCapture(event.pointerId) } catch { /* ignore */ } }
    host.addEventListener('pointerup', endDrag)
    host.addEventListener('pointercancel', endDrag)
    host.addEventListener('dblclick', () => {
      boardCamera.zoom = 1; host.__pan = { x: 0, y: 0 }; apply()
    })
  }

  function opType(op) { return String(op?.t || op?.type || '').toLowerCase() }

  function normalizeBoardOp(raw) {
    const type = opType(raw)
    let op = { ...(raw || {}), t: type }
    if (type === 'chart' && raw?.chart && typeof raw.chart === 'object') op = { ...op, ...raw.chart, t: 'chart' }
    if (type === 'plot' && raw?.plot && typeof raw.plot === 'object') op = { ...op, ...raw.plot, t: 'plot' }
    if (type === 'anim' && raw?.anim && typeof raw.anim === 'object') op = { ...op, ...raw.anim, t: 'anim' }
    if (type === 'math') op.tex = raw?.tex || raw?.latex || raw?.formula || raw?.text || ''
    op.t = type
    return op
  }

  function boardLines(value, perLine) { return Math.max(1, Math.ceil(String(value ?? '').length / perLine)) }

  function estimateBoardOpHeight(op) {
    switch (op.t) {
      case 'title': return 1.6
      case 'h': return 1.4
      case 'p': return boardLines(op.text, 26) * 1.05
      case 'math': { const length = String(op.tex || '').length; return length <= 40 ? 2 : 2 + (Math.ceil(length / 28) - 1) * 1.2 }
      case 'list': return (op.items || []).reduce((sum, item) => sum + boardLines(item, 24), 0) * 1.05
      case 'note': return boardLines(op.text, 24) + 1
      case 'table': return ((op.rows || []).length + 1) * 1.1 + 0.6
      case 'code': return Math.min(14, String(op.code || '').split('\n').length * 0.8 + 1)
      case 'svg': case 'chart': return 8.5
      case 'plot': return (op.equal ? 10 : 9) + (Array.isArray(op.params) ? op.params.length : 0) * 1.1
      case 'anim': return Math.round((Number(op.height) || 300) / 34)
      case 'missing': return op.of === 'plot' ? 9 : 8.5
      default: return 0
    }
  }

  // DSH's two-column pages: explicit col/page/title are honored and estimated
  // heights break columns and pages automatically so nothing runs off the board.
  function layoutBoardOps(steps) {
    const pages = []
    const where = new Map()
    let page = null
    let column = 0
    let used = 0
    let overflowed = false
    const newPage = (title = '') => {
      page = { title, columns: [[], []], titleOp: null }
      pages.push(page); column = 0; used = 0; overflowed = false
    }
    newPage('')
    ;(steps || []).forEach((step, stepIndex) => {
      const ops = Array.isArray(step?.ops) ? step.ops : []
      ops.forEach((rawOp, opIndex) => {
        const op = normalizeBoardOp(rawOp)
        if (!op.id) op.id = `s${stepIndex}-o${opIndex}`
        if (op.t === 'page') {
          if (page.columns[0].length || page.columns[1].length) newPage(op.title || op.text || '')
          else page.title = op.title || op.text || page.title
          where.set(op.id, { page: pages.length - 1, column })
          return
        }
        if (op.t === 'col') {
          if (column === 0) { column = 1; used = 0 }
          else if (overflowed) overflowed = false
          else newPage('')
          where.set(op.id, { page: pages.length - 1, column })
          return
        }
        if (op.t === 'mark') {
          if (where.has(op.ref)) where.set(op.id, where.get(op.ref))
          return
        }
        if (op.t === 'title') {
          if (page.columns[0].length || page.columns[1].length) newPage(op.text || '')
          else { page.title = op.text || page.title; page.titleOp = op }
          where.set(op.id, { page: pages.length - 1, column: 0, title: true })
          return
        }
        if (op.t === 'empty') return
        const height = estimateBoardOpHeight(op)
        if (used > 0 && used + height > 26) {
          if (column === 0) { column = 1; used = 0; overflowed = true }
          else newPage('')
        }
        page.columns[column].push({ op, stepIndex, opIndex, id: op.id })
        where.set(op.id, { page: pages.length - 1, column })
        used += height
      })
    })
    return { pages, where }
  }

  function renderBoardMark(mark) {
    const style = mark.style === 'circle' ? 'aha-markRing' : mark.style === 'box' ? 'aha-markBox' : 'aha-markLine'
    return node('span', style)
  }

  function resolvedBoardTheme() {
    if (state.boardTheme === 'light') return 'light'
    if (state.boardTheme === 'dark') return 'dark'
    return globalThis.matchMedia?.('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  }

  function renderBoard() {
    const body = $('#board-body')
    if (!body) return
    const boardHost = body.parentElement
    if (boardHost) {
      renderBoardCameraButtons(body)
      installBoardCamera(boardHost)
      if (boardHost.__cameraApply) boardHost.__cameraApply()
    }
    const goals = $('#goal-list')
    clear(body)
    clear(goals)
    const session = state.session
    if (!session) {
      renderEmptyBoard(body)
      $('#next-step').disabled = true
      $('#prev-step').disabled = true
      $('#play-step').disabled = true
      $('#replay').disabled = true
      $('#check-slot').replaceChildren()
      return
    }
    const lesson = session.lesson
    const allSteps = Array.isArray(lesson.steps) ? lesson.steps : []
    const total = session.totalSteps || allSteps.length || 0
    const currentIndex = session.session.currentIndex || 0
    const completed = session.session.state === 'completed'
    const step = completed ? null : session.currentStep
    $('#board-kicker').textContent = step?.aside ? `${asideLabel(step.aside.kind)} · 回答问题` : (lesson.unitTitle || lesson.courseTitle || 'AI 教师黑板')
    $('#board-unit').textContent = lesson.unitTitle || lesson.courseTitle || '个人课堂'
    const titleText = completed ? `${lesson.title} · 完成` : (step?.title || lesson.title || 'AI 教师黑板')
    const boardTitle = $('#board-title')
    clear(boardTitle)
    boardTitle.appendChild(node('span', '', titleText))
    $('#classroom-title').textContent = lesson.title || '课堂'
    $('#board-step-chip').textContent = completed ? `${total} / ${total}` : `${Math.min(currentIndex + 1, total)} / ${total}`
    $('#step-print').textContent = completed ? `第 ${total} / ${total} 步` : `第 ${Math.min(currentIndex + 1, total)} / ${total} 步`
    const captionBar = $('#caption-bar')
    captionBar.replaceChildren()
    const activeSync = state.syncPlay && step && state.syncPlay.index === currentIndex && !completed ? state.syncPlay : null
    let captionText = completed ? '这节课的板书已经讲完，可以导出讲义或回看任意一步。' : (step?.say || '老师正在准备板书。')
    if (activeSync) {
      const lines = captionSentences(step?.say || '')
      if (lines.length) captionText = lines[Math.min(activeSync.sentence, lines.length - 1)] || captionText
    }
    appendRich(captionBar, captionText)
    captionBar.style.display = state.captionsVisible ? '' : 'none'
    $('#progress-fill').style.width = `${completed ? 100 : session.progressPercent || 0}%`
    $('#progress-label').textContent = `${completed ? 100 : session.progressPercent || 0}%`
    $('#progress-detail').textContent = completed ? '已完成' : `第 ${Math.min(currentIndex + 1, total)} 步`
    $('#transcript-count').textContent = `${total} 步`
    $('#next-step').textContent = completed ? '已完成' : currentIndex + 1 >= total ? '完成课堂' : '下一步'
    $('#next-step').disabled = completed || !session.canAdvance
    $('#prev-step').disabled = completed ? total === 0 : currentIndex <= 0
    $('#play-step').disabled = completed || !session.currentStep
    $('#replay').disabled = completed || !session.currentStep

    if (completed) {
      body.appendChild(renderCompletion(session))
    } else if (step) {
      const asides = Array.isArray(session.asides) ? session.asides : []
      const anchorId = step.aside?.anchorStepId || session.session?.currentStepId || step.id
      const related = asides.filter((aside) => aside.anchorStepId === anchorId && Array.isArray(aside.steps) && aside.steps.length)
      if (step.aside) body.appendChild(node('span', 'aside-badge', `${asideLabel(step.aside.kind)} · 延伸讲解`))
      const liveAside = state.asidePreviewId ? asides.find((aside) => aside.id === state.asidePreviewId) : null
      if (liveAside) state.session.asidePreview = liveAside
      if (related.length) {
        const before = node('div', 'asides-row')
        before.appendChild(node('span', 'asides-label', `本步旁支 · ${related.length}`))
        related.forEach((aside) => {
          const open = node('button', 'aside-pill', `${aside.kind === 'reexplain' ? '🔄' : aside.kind === 'challenge' || aside.kind === 'correction' ? '🧐' : '✋'} ${clip(aside.label || asideKindLabel(aside.kind), 28)}`)
          open.type = 'button'
          open.addEventListener('click', () => withBusy(open, async () => {
            const list = state.session.lesson?.steps || []
            const hit = list.find((s) => aside.steps && (s.id === aside.steps[0].id || s.id === aside.id))
            if (hit) {
              const index = list.indexOf(hit)
              if (index >= 0 && index <= state.session.session.currentIndex) { await seekTo(index); return }
            }
            state.asidePreviewId = aside.id || ''
            state.session.asidePreview = aside
            renderBoard()
          }))
          before.appendChild(open)
        })
        body.appendChild(before)
      }

      const visibleSteps = allSteps.slice(0, currentIndex + 1)
      const layout = layoutBoardOps(visibleSteps)
      const currentOps = stepOperations(step)
      const sync = state.syncPlay && state.syncPlay.index === currentIndex ? state.syncPlay : null
      // While the synced player is writing, the board shows the ops the
      // narration has already reached; the newest op is drawn chunk by chunk.
      const revealedLimit = sync ? (sync.op < currentOps.length ? sync.op + 1 : Number.POSITIVE_INFINITY)
        : Number.isFinite(state.revealedOps) ? state.revealedOps : Number.POSITIVE_INFINITY
      const syncReveal = (entry) => {
        if (!sync) return 1
        if (entry.stepIndex < currentIndex) return 1
        if (entry.stepIndex > currentIndex) return 0
        if (entry.opIndex < sync.op) return 1
        if (entry.opIndex > sync.op) return 0
        return sync.progress
      }
      const isVisible = (entry) => entry.stepIndex < currentIndex || (entry.stepIndex === currentIndex && entry.opIndex < revealedLimit)
      const marks = new Map()
      visibleSteps.forEach((entryStep, stepIndex) => {
        ;(entryStep.ops || []).forEach((raw, opIndex) => {
          const op = normalizeBoardOp(raw)
          if (op.t !== 'mark' || !op.ref || !(stepIndex < currentIndex || (stepIndex === currentIndex && opIndex < revealedLimit))) return
          const list = marks.get(op.ref) || []
          list.push({ id: op.id || `s${stepIndex}-o${opIndex}`, style: op.style || 'underline' })
          marks.set(op.ref, list)
        })
      })
      let activePage = 0
      currentOps.forEach((raw, index) => {
        if (index >= revealedLimit) return
        const id = raw.id || `s${currentIndex}-o${index}`
        const hit = layout.where.get(id)
        if (hit) activePage = Math.max(activePage, hit.page)
      })
      const pageCount = Math.max(1, layout.pages.length)
      const pagesView = state.boardView === 'pages'
      if (state.lastBoardActivePage !== activePage) {
        state.lastBoardActivePage = activePage
        state.boardPage = activePage
      }
      const shownPage = Math.max(0, Math.min(pageCount - 1, Number.isFinite(state.boardPage) ? state.boardPage : activePage))
      const shownPages = pagesView
        ? [layout.pages[shownPage]].filter(Boolean)
        : layout.pages.filter((_, index) => index <= activePage)

      const boardRoot = node('div', 'aha-board')
      boardRoot.dataset.theme = resolvedBoardTheme()
      boardRoot.dataset.font = state.boardFont === 'standard' ? 'standard' : 'hand'
      boardRoot.dataset.view = pagesView ? 'pages' : 'canvas'

      if (pagesView && pageCount > 1) {
        const pager = node('div', 'aha-pager')
        for (let index = 0; index <= Math.max(activePage, shownPage); index += 1) {
          const button = node('button', '', String(index + 1))
          button.type = 'button'
          button.dataset.active = String(index === shownPage)
          button.setAttribute('aria-label', `第 ${index + 1} 页`)
          button.addEventListener('click', () => { state.boardPage = index; renderBoard() })
          pager.appendChild(button)
        }
        boardRoot.appendChild(pager)
      }

      const world = node('div', pagesView ? 'aha-boardScroll' : 'aha-canvasWorld')
      let renderedAny = false
      shownPages.forEach((pageData, pageOffset) => {
        const pageIndex = pagesView ? shownPage : layout.pages.indexOf(pageData)
        const frame = node('section', pagesView ? 'aha-boardPage' : 'aha-frame')
        frame.dataset.frame = String(pageIndex)
        if (pageData.title) {
          const headingTitle = normalizeBoardOp({ ...(pageData.titleOp || {}), t: 'title', text: pageData.title })
          const h = node('h2', 'aha-boardTitle')
          const span = node('span')
          appendRich(span, pageData.title)
          h.appendChild(span)
          frame.appendChild(h)
          renderedAny = true
        }
        const cols = node('div', 'aha-cols')
        pageData.columns.forEach((columnEntries, columnIndex) => {
          const col = node('div', 'aha-colBody')
          col.dataset.col = String(columnIndex)
          columnEntries.forEach((entry) => {
            if (!isVisible(entry)) return
            const opMarks = marks.get(entry.id) || marks.get(entry.op.id) || []
            col.appendChild(renderOp(entry.op, entry.stepIndex === currentIndex && entry.opIndex === Math.min(revealedLimit - 1, currentOps.length - 1), opMarks, Boolean(step.aside), syncReveal(entry)))
            renderedAny = true
          })
          cols.appendChild(col)
        })
        frame.appendChild(cols)
        world.appendChild(frame)
      })
      boardRoot.appendChild(world)

      if (!renderedAny) {
        const hint = node('div', 'board-writing-hint')
        hint.appendChild(node('strong', '', state.playing ? '老师正在写第一行…' : '老师正在讲解'))
        hint.appendChild(node('p', '', step.say || '这一步以口述讲解为主，请听老师说完。'))
        boardRoot.appendChild(hint)
      }
      body.appendChild(boardRoot)

      if (state.session.asidePreview) {
        const preview = state.session.asidePreview
        const box = node('section', 'aside-preview')
        const head = node('div', 'aside-preview-head')
        head.appendChild(node('strong', '', preview.label || asideKindLabel(preview.kind)))
        const close = node('button', 'icon-button', '×'); close.type = 'button'; close.setAttribute('aria-label', '关闭旁支')
        close.addEventListener('click', () => { state.asidePreviewId = ''; state.session.asidePreview = null; renderBoard() })
        head.appendChild(close); box.appendChild(head)
        ;(preview.steps || []).forEach((asideStep) => {
          const item = node('article', 'aside-step')
          if (asideStep.title) item.appendChild(node('h4', '', asideStep.title))
          ;(asideStep.ops || []).forEach((op, index) => item.appendChild(renderOp(normalizeBoardOp(op), index === (asideStep.ops || []).length - 1, [], true)))
          if (asideStep.say) { const asideSay = node('p', 'aside-say'); appendRich(asideSay, asideStep.say); item.appendChild(asideSay) }
          box.appendChild(item)
        })
        body.appendChild(box)
      }
    }
    renderGoals(lesson, session)
    renderTranscript(session)
    renderCheck(session)
    updatePlayButton()
  }

  function renderEmptyBoard(board) {
    $('#board-kicker').textContent = '准备上课'
    $('#board-unit').textContent = '个人课堂'
    $('#board-title').textContent = '让一个知识点真正讲清楚'
    $('#classroom-title').textContent = 'AI 教师黑板'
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
    inner.appendChild(node('strong', '', state.courses.length ? '从课程继续学习' : '先准备第一堂课'))
    inner.appendChild(node('p', '', state.courses.length ? '选择一门课，课堂进度会自动恢复。' : '在首页写下学习目标，或载入示例课。'))
    const actions = node('div', 'toolbar center')
    const courses = node('button', 'btn small', '打开课程库')
    courses.addEventListener('click', () => switchView('courses'))
    const sample = node('button', 'btn small primary', '载入示例课')
    sample.addEventListener('click', () => withBusy(sample, loadSample))
    actions.append(courses, sample)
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
    const actions = node('div', 'toolbar center')
    const library = node('button', 'btn small', '回到课程')
    library.addEventListener('click', () => switchView('courses'))
    const practice = node('button', 'btn small primary', '查看练习与掌握度')
    practice.addEventListener('click', () => switchView('practice'))
    actions.append(library, practice)
    inner.appendChild(actions)
    box.appendChild(inner)
    return box
  }

  function renderGoals(lesson, session) {
    const goals = lesson.objectives?.length ? lesson.objectives : (lesson.concepts || []).map((concept) => concept.label)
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
      if (index < currentGoal) mark.classList.add('done')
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

  async function skipCurrentCheck() {
    if (!state.session) return
    const check = state.session.currentStep?.check
    if (!check) return
    stopPlayback()
    try {
      const view = await call('teacher.session_advance', {
        sessionId: state.session.session.id,
        delta: 1,
        expectedIndex: state.session.session.currentIndex,
        requireCheckComplete: false,
      })
      if (signal.aborted) return
      state.session = view
      state.checkKey = ''; state.choice = null; state.hintsUsed = 0; state.hintsShown = 0
      state.revealedOps = Number.POSITIVE_INFINITY; state.checkExplanation = ''
      renderBoard(); await refreshAll()
    } catch (error) { showToast(error.message) }
  }

  function renderCheck(session) {
    const slot = $('#check-slot')
    if (!slot) return
    clear(slot)
    slot.classList.remove('has-check')
    if (!session || session.session.state === 'completed') return
    const check = session.currentStep?.check
    if (!check) return
    // While the synced player is still writing this step, keep the check
    // hidden so the board and narration finish first, like a real teacher.
    if (state.syncPlay && state.syncPlay.index === session.session.currentIndex) return
    const attempts = (session.answers || []).filter((answer) => answer.checkId === check.id)
    const latest = attempts.length ? { ...attempts[attempts.length - 1], explanation: attempts[attempts.length - 1].explanation || state.checkExplanation || '' } : null
    const key = `${session.session.id}:${check.id}`
    if (state.checkKey !== key) {
      state.checkKey = key
      state.choice = null
      state.confidence = 'unsure'
      state.hintsUsed = 0
      state.hintsShown = 0
    }
    const card = node('section', 'check-card')
    const head = node('div', 'check-head')
    head.appendChild(node('div', 'check-icon', '?'))
    const promptBlock = node('div', 'check-prompt')
    promptBlock.appendChild(node('p', 'check-title', `随堂检查 · ${checkKind(check.kind)}`))
    const prompt = node('p')
    appendRich(prompt, check.prompt)
    promptBlock.appendChild(prompt)
    head.appendChild(promptBlock)
    card.appendChild(head)
    const body = node('div', 'check-body')
    card.appendChild(body)
    if (latest) {
      const feedback = node('div', `check-feedback${latest.correct || latest.needsReview ? '' : ' wrong'}`)
      appendRich(feedback, latest.feedback || (latest.needsReview ? '已保存，等待老师复核。' : '已记录。'))
      body.appendChild(feedback)
      const explanation = latest.explanation || state.checkExplanation
      if (explanation) {
        const explanationBox = node('div', 'check-explanation')
        explanationBox.appendChild(node('strong', '', '解析'))
        const explanationText = node('p')
        appendRich(explanationText, explanation)
        explanationBox.appendChild(explanationText)
        body.appendChild(explanationBox)
      }
      if (latest.needsReview || latest.correct) {
        slot.appendChild(card)
        slot.classList.add('has-check')
        return
      }
    }
    const retry = Boolean(latest)
    if (retry && check.hints?.length) {
      const retryHead = node('div', 'check-retry-head')
      retryHead.appendChild(node('strong', '', '再试一次，订正后可以重新提交。'))
      const retryPrompt = node('p', 'muted tiny', '对照老师的反馈，修正你的答案。')
      retryHead.appendChild(retryPrompt)
      body.prepend(retryHead)
    }
    if (check.kind === 'choice' || check.kind === 'multi') {
      const grid = node('div', 'choice-grid')
      ;(check.options || []).forEach((option, index) => {
        const choice = node('button', 'choice')
        choice.type = 'button'
        if (check.kind === 'multi') {
          if (!Array.isArray(state.choice)) state.choice = []
          choice.classList.toggle('selected', state.choice.includes(index))
        } else {
          choice.classList.toggle('selected', state.choice === index)
        }
        const optionCopy = node('span', 'choice-copy')
        appendOption(optionCopy, option)
        choice.append(node('span', 'choice-key', String.fromCharCode(65 + index)), optionCopy)
        choice.addEventListener('click', () => {
          if (check.kind === 'multi') {
            if (!Array.isArray(state.choice)) state.choice = []
            if (state.choice.includes(index)) state.choice = state.choice.filter((value) => value !== index)
            else state.choice = [...state.choice, index].sort((a, b) => a - b)
            grid.querySelectorAll('.choice').forEach((item, itemIndex) => item.classList.toggle('selected', state.choice.includes(itemIndex)))
          } else {
            state.choice = index
            grid.querySelectorAll('.choice').forEach((item) => item.classList.toggle('selected', item === choice))
          }
          const submit = slot.querySelector('.check-actions .btn.primary')
          if (submit) submit.disabled = check.kind === 'multi' ? !(Array.isArray(state.choice) && state.choice.length) : state.choice === null
        })
        grid.appendChild(choice)
      })
      body.appendChild(grid)
    } else {
      const input = node(check.kind === 'number' || check.kind === 'blank' ? 'input' : 'textarea', `answer-input${check.kind === 'work' ? ' work' : ''}`)
      input.id = 'check-answer'
      input.placeholder = answerPlaceholder(check)
      if (input instanceof HTMLInputElement) {
        input.type = 'text'
        if (check.kind === 'number') input.inputMode = 'decimal'
      } else input.rows = check.kind === 'work' ? 5 : 3
      body.appendChild(input)
    }
    const confidence = node('div', 'confidence-row')
    confidence.appendChild(node('span', '', '你对这个答案有多确定？'))
    ;[['sure', '很确定'], ['unsure', '有点犹豫'], ['guess', '猜的']].forEach(([value, label]) => {
      const button = node('button', 'confidence', label)
      button.type = 'button'
      button.classList.toggle('active', state.confidence === value)
      button.addEventListener('click', () => {
        state.confidence = value
        confidence.querySelectorAll('.confidence').forEach((item) => item.classList.toggle('active', item === button))
      })
      confidence.appendChild(button)
    })
    body.appendChild(confidence)
    if (check.hints?.length) {
      const hintButton = node('button', 'btn small ghost', state.hintsShown ? `再看一条提示（${state.hintsShown}/${check.hints.length}）` : '给我一点提示')
      hintButton.type = 'button'
      hintButton.disabled = state.hintsShown >= check.hints.length
      hintButton.addEventListener('click', () => {
        state.hintsShown = Math.min(check.hints.length, state.hintsShown + 1)
        state.hintsUsed = state.hintsShown
        renderCheck(state.session)
      })
      body.appendChild(hintButton)
      if (state.hintsShown) {
        const hints = node('div', 'hints')
        for (let index = 0; index < state.hintsShown; index += 1) hints.appendChild(node('div', '', `提示 ${index + 1}：${check.hints[index]}`))
        body.appendChild(hints)
      }
    }
    const actions = node('div', 'check-actions')
    actions.appendChild(node('span', 'muted tiny', retry ? '可以修正后再次提交' : '提交后会立即反馈'))
    if (retry) {
      const back = node('button', 'btn small ghost', '回白板重讲这一步')
      back.type = 'button'
      back.addEventListener('click', () => {
        stopPlayback()
        state.revealedOps = Number.POSITIVE_INFINITY
        beginPlayback(false)
        document.querySelector('.board-shell')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
      })
      actions.appendChild(back)
    }
    const submit = node('button', 'btn primary', retry ? '再次提交' : '提交答案')
    submit.type = 'button'
    if (!retry && check.kind === 'choice' && state.choice === null) submit.disabled = true
    if (!retry && check.kind === 'multi' && !(Array.isArray(state.choice) && state.choice.length)) submit.disabled = true
    submit.addEventListener('click', () => withBusy(submit, () => submitAnswer(check)))
    actions.appendChild(submit)
    if (!retry) {
      const skip = node('button', 'btn small ghost', '跳过')
      skip.type = 'button'
      skip.addEventListener('click', () => withBusy(skip, skipCurrentCheck))
      actions.insertBefore(skip, submit)
    }
    body.appendChild(actions)
    slot.appendChild(card)
    slot.classList.add('has-check')
  }

  function checkKind(kind) {
    return { choice: '选择', multi: '多选', blank: '填空', number: '计算', short: '简答', work: '过程题' }[kind] || '理解'
  }

  function answerPlaceholder(check) {
    if (check.kind === 'number') return check.unit ? `输入数字（单位：${check.unit}）` : '输入数字或分数'
    if (check.kind === 'blank') return '填写关键词'
    if (check.kind === 'short') return '用自己的话回答'
    if (check.kind === 'multi') return '选择所有正确选项'
    return '写下你的推导过程'
  }

  function asideLabel(kind) {
    return { question: '举手提问', reexplain: '换个讲法', correction: '订正' }[kind] || '延伸'
  }

  // Chart data is normalized the way DSH's board does it: points may be
  // [x, y] pairs or {x, y} objects, and non-finite values are dropped.
  function normalizeChartOp(op) {
    const raw = op.chart && typeof op.chart === 'object' ? { ...op, ...op.chart } : op
    const cleanPoint = (point) => {
      if (Array.isArray(point) && point.length >= 2) {
        const x = Number(point[0]); const y = Number(point[1])
        return Number.isFinite(x) && Number.isFinite(y) ? [x, y] : null
      }
      if (point && typeof point === 'object') {
        const x = Number(point.x); const y = Number(point.y)
        return Number.isFinite(x) && Number.isFinite(y) ? [x, y] : null
      }
      return null
    }
    const series = (Array.isArray(raw.series) ? raw.series : []).slice(0, 12).map((item) => {
      const source = item && typeof item === 'object' ? item : {}
      const points = (Array.isArray(source.points) ? source.points : []).slice(0, 400).map(cleanPoint).filter(Boolean)
      return { name: String(source.name || ''), points }
    }).filter((item) => item.points.length)
    const data = (Array.isArray(raw.data) ? raw.data : []).slice(0, 60).map((item) => {
      if (!item || typeof item !== 'object') return null
      const value = Number(item.value)
      if (!Number.isFinite(value)) return null
      if (item.label !== undefined) return { label: String(item.label), value }
      if (item.x !== undefined) return { label: String(item.x), value }
      if (item.name !== undefined) return { label: String(item.name), value }
      return null
    }).filter(Boolean)
    return {
      kind: ['line', 'bar', 'scatter', 'pie', 'area'].includes(String(raw.kind || '').toLowerCase()) ? String(raw.kind).toLowerCase() : 'line',
      title: String(raw.title || ''),
      xLabel: String(raw.xLabel || raw?.x?.label || ''),
      yLabel: String(raw.yLabel || raw?.y?.label || ''),
      series, data,
    }
  }

  function renderChartFigure(op, isLatest) {
    const figure = node('div', 'aha-op-figure board-figure-wrap')
    try {
      const raw = normalizeChartOp(op)
      if (!raw.series.length && !raw.data.length) throw new Error('empty chart')
      const markup = chartSvg(raw)
      const safe = sanitizeSvg(markup)
      if (!safe) throw new Error('empty chart')
      const holder = node('div', 'aha-op-figureInner board-svg board-chart')
      holder.innerHTML = safe
      if (isLatest) animateSvgStrokes(holder)
      figure.appendChild(holder)
    } catch {
      figure.appendChild(node('div', 'aha-op-missing board-figure-missing', '图表加载失败，老师会用文字继续讲解。'))
    }
    const caption = op.caption || op.title
    if (caption) figure.appendChild(node('span', 'aha-figCaption caption-op', caption))
    return figure
  }

  function renderPlotFigure(op, isLatest) {
    const raw = op.plot && typeof op.plot === 'object' ? { ...op, ...op.plot } : op
    const figure = node('div', 'aha-plot board-plot-wrap')
    try {
      const normalized = normalizePlot(raw)
      if (!normalized) throw new Error('invalid plot')
      const prepared = preparePlot(normalized)
      if (!prepared) throw new Error('plot cannot be prepared')
      const values = defaultValues(normalized)
      const holder = node('div', 'aha-op-figureInner board-svg board-plot')
      const paint = () => {
        const safe = sanitizeSvg(plotSvg(normalized, values, { prepared }))
        if (safe) holder.innerHTML = safe
      }
      paint()
      figure.appendChild(holder)
      if (normalized.params?.length) {
        const sliders = node('div', 'aha-plotSliders plot-sliders')
        normalized.params.forEach((param, index) => {
          const row = node('label', 'aha-plotSlider plot-slider')
          const name = node('span', 'aha-plotName plot-slider-name', param.label || param.name)
          const input = document.createElement('input')
          input.type = 'range'
          input.min = String(param.min); input.max = String(param.max); input.step = String(param.step)
          input.value = String(values[index] ?? param.value)
          const out = node('span', 'aha-plotValue plot-slider-value', formatPlotValue(values[index] ?? param.value))
          input.addEventListener('input', () => {
            values[index] = Number(input.value)
            out.textContent = formatPlotValue(values[index])
            paint()
          })
          row.append(name, input, out)
          sliders.appendChild(row)
        })
        figure.appendChild(sliders)
      }
      if (normalized.caption || normalized.title) figure.appendChild(node('span', 'aha-figCaption caption-op', normalized.caption || normalized.title))
    } catch {
      figure.appendChild(node('div', 'aha-op-missing board-figure-missing', '函数图像加载失败，老师会用文字继续讲解。'))
    }
    return figure
  }

  function formatPlotValue(value) {
    const n = Number(value)
    if (!Number.isFinite(n)) return ''
    return Math.abs(n) >= 100 ? n.toFixed(0) : Number(n.toFixed(2)).toString()
  }

  const animationFrames = new Set()
  globalThis.addEventListener('message', (event) => {
    const frame = [...animationFrames].find((item) => item.isConnected && item.contentWindow === event.source)
    if (!frame) return
    if (reportedAnimationError(event.data)) {
      animationFrames.delete(frame)
      frame.hidden = true
      const fallback = frame.__animFallback
      if (fallback) fallback.hidden = false
      return
    }
    const height = reportedAnimationHeight(event.data)
    if (height) frame.style.height = `${Math.max(Number(frame.__animBase) || 200, Math.min(ANIMATION_MAX_HEIGHT, height))}px`
  })

  function renderAnimFigure(op, isLatest) {
    const raw = op.anim && typeof op.anim === 'object' ? { ...op, ...op.anim } : op
    const figure = node('div', 'aha-op-figure board-figure-wrap')
    const dark = resolvedBoardTheme() !== 'light'
    const fallback = node('div', 'aha-op-missing board-figure-missing board-anim-fallback', '动画未能播放，继续用文字讲解。')
    fallback.hidden = true
    if (!raw?.html || String(raw.html).length > 64000) {
      figure.appendChild(node('div', 'aha-op-missing board-figure-missing', '动画内容为空或过大。'))
      return figure
    }
    const base = Math.max(120, Math.min(560, Number(raw.height) || 300))
    const frame = document.createElement('iframe')
    frame.className = 'aha-op-anim board-anim'
    frame.setAttribute('sandbox', 'allow-scripts')
    frame.setAttribute('referrerpolicy', 'no-referrer')
    frame.setAttribute('title', op.caption || raw.caption || '板书动画')
    frame.style.height = `${base}px`
    frame.__animBase = base
    frame.__animFallback = fallback
    frame.srcdoc = animationDocument(String(raw.html), dark ? 'dark' : 'light')
    animationFrames.add(frame)
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(() => {
      if (!frame.isConnected) { observer.disconnect(); animationFrames.delete(frame); return }
      const scaled = Math.round(base * Math.max(0.55, Math.min(1, frame.clientWidth / 560)))
      if (scaled && frame.style.height !== `${Math.max(base, scaled)}px`) frame.style.height = `${Math.max(scaled, 120)}px`
    }) : null
    if (observer) { const mount = () => { if (frame.isConnected) observer.observe(frame); else setTimeout(mount, 40) }; mount() }
    if (raw.poster) { try { const poster = sanitizeSvg(String(raw.poster)); if (poster) fallback.innerHTML = poster } catch { /* keep text fallback */ } }
    figure.appendChild(frame)
    figure.appendChild(fallback)
    const caption = op.caption || raw.caption
    if (caption) figure.appendChild(node('span', 'aha-figCaption caption-op', caption))
    return figure
  }

  function renderSvgFigure(op, isLatest) {
    const figure = node('div', 'aha-op-figure board-figure-wrap')
    try {
      const safe = sanitizeSvg(String(op.svg || ''))
      if (!safe) throw new Error('unsafe svg')
      const doc = new DOMParser().parseFromString(safe, 'image/svg+xml')
      const svg = doc.documentElement
      if (!svg || svg.nodeName.toLowerCase() !== 'svg' || doc.querySelector('parsererror')) throw new Error('bad svg')
      svg.classList.add('board-figure-svg')
      svg.setAttribute('role', 'img')
      svg.setAttribute('aria-label', op.caption || '板书示意图')
      const holder = node('div', 'aha-op-figureInner board-svg')
      holder.appendChild(document.importNode(svg, true))
      figure.appendChild(holder)
      if (isLatest) animateSvgStrokes(holder)
    } catch {
      figure.appendChild(node('div', 'aha-op-missing board-figure-missing', '图示加载失败，老师会用文字继续讲解。'))
    }
    if (op.caption) figure.appendChild(node('span', 'aha-figCaption caption-op', op.caption))
    return figure
  }

  function animateSvgStrokes(holder) {
    if (!holder || typeof holder.querySelectorAll !== 'function') return
    const shapes = [...holder.querySelectorAll('path,line,polyline,polygon,rect,circle,ellipse')]
    if (!shapes.length) return
    shapes.forEach((shape, index) => {
      if (typeof shape.getTotalLength !== 'function') return
      let length = 0
      try { length = shape.getTotalLength() } catch { length = 0 }
      if (!length) return
      try {
        const duration = 650; const delay = Math.min(420, index * 110)
        shape.style.strokeDasharray = `${length}`; shape.style.strokeDashoffset = `${length}`
        shape.getBoundingClientRect()
        shape.style.transition = `stroke-dashoffset ${duration}ms ease ${delay}ms`
        shape.style.strokeDashoffset = '0'
        setTimeout(() => { shape.style.strokeDasharray = ''; shape.style.strokeDashoffset = ''; shape.style.transition = '' }, duration + delay + 30)
      } catch { /* best effort */ }
    })
  }

  // Reveal a value only up to count visible characters (count < 0 means fully).
  // Like DSH's sliceInline, a formula appears whole once its share is reached
  // and is never split mid-TeX.
  function sliceReveal(value, count) {
    const text = String(value ?? '')
    if (!Number.isFinite(count) || count < 0) return text
    return sliceInline(text, Math.floor(count))
  }

  // Split inline text into plain runs and whole formulas/bold/highlight spans.
  function splitInline(text) {
    const source = String(text ?? '')
    const pattern = /(\$\$[\s\S]+?\$\$|\$[^$\n]+\$|\*\*[^*\n]+\*\*|\*[^*\n]+\*|`[^`\n]+`)/g
    const segs = []
    let last = 0
    for (const match of source.matchAll(pattern)) {
      if (match.index > last) segs.push({ kind: 'text', text: source.slice(last, match.index), plain: source.slice(last, match.index) })
      const token = match[0]
      if (token.startsWith('$')) segs.push({ kind: 'math', text: token, plain: token.slice(token.startsWith('$$') ? 2 : 1, token.startsWith('$$') ? -2 : -1) })
      else if (token.startsWith('**')) segs.push({ kind: 'bold', text: token, plain: token.slice(2, -2) })
      else if (token.startsWith('*')) segs.push({ kind: 'mark', text: token, plain: token.slice(1, -1) })
      else segs.push({ kind: 'code', text: token, plain: token.slice(1, -1) })
      last = match.index + token.length
    }
    if (last < source.length) segs.push({ kind: 'text', text: source.slice(last), plain: source.slice(last) })
    return segs
  }

  // Same contract as DSH: 'math' stays whole; text runs are cut by visible
  // characters; bold/mark keep their markup so rich rendering still applies.
  function sliceInline(value, count) {
    const out = []
    let left = Math.max(0, count)
    for (const seg of splitInline(value)) {
      if (left <= 0) break
      const chars = [...String(seg.plain ?? '')]
      if (seg.kind === 'math') {
        out.push(seg.text)
        left -= Math.max(1, chars.length)
        continue
      }
      if (chars.length <= left) { out.push(seg.text); left -= chars.length; continue }
      const partial = chars.slice(0, Math.max(0, Math.floor(left))).join('')
      if (seg.kind === 'bold') out.push('**' + partial + '**')
      else if (seg.kind === 'mark') out.push('*' + partial + '*')
      else if (seg.kind === 'code') out.push('`' + partial + '`')
      else out.push(partial)
      left = 0
    }
    return out.join('')
  }

  // A formula's visible width in characters, matching DSH's inlineLength.
  function inlineVisibleLength(value) {
    return splitInline(value).reduce((sum, seg) => sum + ([...String(seg.plain ?? '')].length || 1), 0)
  }

  function renderOp(rawOp, isLatest = false, marks = [], isAside = false, reveal = 1) {
    const op = normalizeBoardOp(rawOp)
    const type = op.t
    if (!type || type === 'mark' || type === 'col' || type === 'page' || type === 'empty') return document.createDocumentFragment()
    const wrapper = node('div', `aha-op board-section aha-op-${type}${isLatest ? ' is-now' : ''}`)
    wrapper.dataset.t = type
    wrapper.dataset.op = op.id || ''
    if (isLatest) wrapper.dataset.now = 'true'
    if (isAside) wrapper.dataset.aside = 'true'
    if (op.at !== undefined) wrapper.dataset.at = String(op.at)
    if (Number.isFinite(reveal) && reveal < 1) wrapper.dataset.writing = 'true'
    if (type === 'missing') {
      const label = op.of === 'anim' ? '动画未能播放，继续用文字讲解。' : '图示暂时无法绘制，老师会用文字继续讲解。'
      const missing = node('div', 'aha-op-missing')
      const head = node('div', 'aha-op-missingHead'); head.append(node('span', '', '⚠'), node('span', '', label))
      missing.appendChild(head)
      if (op.caption) { const cap = node('div', 'aha-figCaption'); appendRich(cap, op.caption); missing.appendChild(cap) }
      if (op.formula) missing.appendChild(node('code', 'aha-op-missingFormula', op.formula))
      wrapper.appendChild(missing)
    }
    else if (type === 'chart') wrapper.appendChild(renderChartFigure(op, isLatest))
    else if (type === 'plot') wrapper.appendChild(renderPlotFigure(op, isLatest))
    else if (type === 'anim') wrapper.appendChild(renderAnimFigure(op, isLatest))
    else if (type === 'svg') wrapper.appendChild(renderSvgFigure(op, isLatest))
    else if (type === 'title' || type === 'h' || type === 'p' || type === 'note') {
      const textValue = String(op.text ?? op.content ?? '')
      if (!textValue.trim()) return document.createDocumentFragment()
      const inner = type === 'note' ? node('div', 'aha-op-note note-op') : type === 'h' ? node('div', 'aha-op-h') : type === 'title' ? node('div', 'aha-op-h aha-op-title') : node('div', 'aha-op-p')
      if (type === 'note') { inner.dataset.tone = op.tone || 'key'; inner.classList.add(`note-${op.tone || 'key'}`) }
      const total = inlineVisibleLength(textValue)
      const shownText = reveal >= 1 ? textValue : sliceReveal(textValue, total * Math.max(0, reveal))
      if (type === 'h') { const span = node('span'); appendRich(span, shownText); inner.appendChild(span) }
      else appendRich(inner, shownText)
      wrapper.appendChild(inner)
    } else if (type === 'math') {
      const tex = op.tex || op.latex || op.formula || op.text || ''
      if (!String(tex).trim()) return document.createDocumentFragment()
      const inner = node('div', 'aha-op-math formula')
      appendFormula(inner, tex)
      if (op.caption) inner.appendChild(node('span', 'aha-figCaption caption-op', op.caption))
      wrapper.appendChild(inner)
    } else if (type === 'list') {
      const list = node(op.ordered ? 'ol' : 'ul', 'aha-op-list board-list')
      const items = op.items || []
      if (reveal >= 1) items.forEach((item) => { const li = document.createElement('li'); appendRich(li, item); list.appendChild(li) })
      else {
        const budget = Math.max(1, Math.floor(items.join(' ').length * Math.max(0, reveal)))
        let used = 0
        for (const item of items) {
          if (used >= budget) break
          const li = document.createElement('li')
          const take = Math.min([...String(item)].length, budget - used)
          appendRich(li, sliceReveal(item, take))
          list.appendChild(li)
          used += take
        }
      }
      wrapper.appendChild(list)
    } else if (type === 'table') {
      const table = node('table', 'aha-op-table board-table')
      let rows = Array.isArray(op.rows) ? op.rows : []
      if (Array.isArray(op.head) && op.head.length) rows = [op.head, ...rows]
      rows.forEach((row, rowIndex) => {
        const tr = document.createElement('tr')
        ;(row || []).forEach((cell) => { const td = document.createElement(rowIndex === 0 ? 'th' : 'td'); appendRich(td, cell); tr.appendChild(td) })
        table.appendChild(tr)
      })
      wrapper.appendChild(table)
      if (op.caption) wrapper.appendChild(node('span', 'aha-figCaption caption-op', op.caption))
    } else if (type === 'code') {
      const pre = node('pre', 'aha-op-code board-code', op.code || op.text || '')
      if (op.lang) pre.dataset.lang = String(op.lang)
      wrapper.appendChild(pre)
      if (op.caption) wrapper.appendChild(node('span', 'aha-figCaption caption-op', op.caption))
    }
    for (const mark of marks) wrapper.appendChild(renderBoardMark(mark))
    return wrapper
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
    if (state.playing || state.syncPlay || playbackRun) stopPlayback()
    state.session = view
    state.asidePreviewId = ''
    state.checkKey = ''
    state.choice = null
    state.confidence = 'unsure'
    state.hintsUsed = 0
    state.hintsShown = 0
    state.revealedOps = Number.POSITIVE_INFINITY
    state.pageOpIndex = 0
    state.boardPage = 0
    state.lastBoardActivePage = -1
    state.checkExplanation = ''
    const boardShell = $('#board-body')?.parentElement
    if (boardShell) { boardShell.__pan = { x: 0, y: 0 }; boardShell.__cameraApply?.() }
    boardCamera.zoom = 1
    switchView('classroom')
    closeClassMenus()
    renderBoard()
    await refreshAll()
    if (state.autoPlay && state.session?.currentStep && !state.session.currentStep.check) beginPlayback(true)
  }

  async function startFromCheck(lessonId, checkId) {
    await startLesson(lessonId, { startCheckId: checkId, mode: 'review', restart: true })
  }

  async function loadSample() {
    const lesson = await call('teacher.sample_create', { idempotencyKey: 'ui-builtin-pythagoras-v2' })
    if (signal.aborted) return
    await startLesson(lesson.id)
    await refreshAll()
  }

  async function submitAnswer(check) {
    let answer
    if (check.kind === 'choice' || check.kind === 'multi') {
      if (check.kind === 'multi') {
        if (!Array.isArray(state.choice) || !state.choice.length) return showToast('至少选择一个答案')
      } else if (state.choice === null) return showToast('先选择一个答案')
      answer = state.choice
    } else {
      const input = $('#check-answer')
      answer = input?.value?.trim() || ''
      if (!answer) {
        input?.focus()
        return showToast('先写出你的答案')
      }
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
    state.checkExplanation = result.explanation || result.answer?.explanation || ''
    state.checkKey = ''
    state.choice = null
    state.confidence = 'unsure'
    state.hintsUsed = 0
    state.hintsShown = 0
    renderBoard()
    await refreshAll()
    if (result.answer.needsReview) showToast('答案已保存，等待老师复核。')
    else if (result.answer.correct) {
      showToast('回答正确，可以继续下一步。')
      if (state.autoPlay) continueAfterCheck(true)
    }
  }

  async function moveSession(delta) {
    if (!state.session || state.sessionNavigating) return
    state.sessionNavigating = true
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
    state.pageOpIndex = 0
      state.checkExplanation = ''
      renderBoard()
      await refreshAll()
    } catch (error) {
      if (/check before advancing/i.test(error.message)) showToast('请先完成当前随堂检查。')
      else if (/changed/i.test(error.message)) {
        showToast('课堂进度已在另一处更新，正在刷新。')
        await refreshAll()
      } else showToast(error.message)
    } finally {
      state.sessionNavigating = false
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
    state.pageOpIndex = 0
      renderBoard()
    } catch (error) {
      showToast(error.message)
    }
  }

  // ── Board-synced player (aligned with DSH aha-tutor's player.js) ──
  // Ops carry "at" = 0-based sentence index. While the narration runs, each
  // sentence reveals the ops it owns; the newest op is written out character
  // by character, and the caption follows the sentence being spoken.
  const BOARD_STEP_GAP_MS = 450
  const BOARD_WRITE_LEAD = 0.85
  const BOARD_CATCH_UP = 2.5
  const BOARD_SYLLABLE_MS = 1000 / 4.4
  const BOARD_DIGIT_MS = BOARD_SYLLABLE_MS * 0.85
  const BOARD_WORD_MS = 1000 / 2.6
  const BOARD_LETTER_MS = 350
  const BOARD_MID_PAUSE_MS = 300
  const BOARD_END_PAUSE_MS = 400
  const BOARD_CJK = /[぀-ヿ㐀-䶿一-鿿가-힯]/gu
  const BOARD_NUMBER = /(?:(?<![\p{L}\p{N}.])[-−])?\d+(?:\.\d+)?/gu
  const BOARD_MID = /[，、：；,;:]|[—–]+|…+/gu
  const BOARD_END = /[。！？!?]+|\.(?=\s|$)/gu
  const BOARD_SYMBOLS = { '×': 1, '·': 1, '⋅': 1, '÷': 2, '/': 1, '+': 1, '−': 1, '±': 2, '=': 2, '≈': 3, '≠': 3, '≡': 3, '∝': 3, '<': 2, '>': 2, '≤': 4, '≥': 4, '→': 1, '←': 1, '⇒': 2, '↔': 2, '⇔': 2, '%': 3, '‰': 3, '°': 1, '√': 2, '∛': 3, '∞': 3, '∫': 2, '∑': 2, '∏': 2, '∂': 2, '∇': 2, '∈': 2, '∉': 3, '⊂': 2, '∪': 1, '∩': 1, '∠': 1, '⊥': 2, '∥': 2, '△': 3, '′': 1, '″': 1, '²': 2, '³': 2 }
  const BOARD_LETTER_CAPS = new Set(['α','β','γ','δ','ε','ζ','θ','λ','μ','π','ρ','σ','τ','φ','ω','Γ','Δ','Θ','Λ','Ξ','Π','Σ','Φ','Ψ','Ω'])

  function boardSyllables(digits) {
    const value = digits.replace(/^0+(?=\d)/u, '')
    if (value.length > 4) return value.length
    let count = 0; let gap = false
    for (let i = 0; i < value.length; i += 1) {
      const place = value.length - 1 - i
      if (value[i] === '0') { gap = count > 0; continue }
      if (gap) count += 1
      gap = false
      count += place === 0 || (place === 1 && i === 0 && value[i] === '1') ? 1 : 2
    }
    return Math.max(1, count)
  }

  function boardNumberSyllables(token) {
    const unsigned = token.replace(/^[-−]/u, '')
    const [whole, fraction = ''] = unsigned.split('.')
    return (unsigned === token ? 0 : 1) + boardSyllables(whole) + (fraction ? 1 + fraction.length : 0)
  }

  function estimateSpeechMs(value, rate = 1) {
    let rest = String(value ?? '').normalize('NFC')
    let digits = 0
    rest = rest.replace(BOARD_NUMBER, (token) => { digits += boardNumberSyllables(token); return ' ' })
    const pauses = (rest.match(BOARD_MID) ?? []).length * BOARD_MID_PAUSE_MS + (rest.match(BOARD_END) ?? []).length * BOARD_END_PAUSE_MS
    const cjk = (rest.match(BOARD_CJK) ?? []).length
    rest = rest.replace(BOARD_CJK, ' ')
    let symbols = 0
    for (const ch of rest) {
      if (BOARD_SYMBOLS[ch]) symbols += BOARD_SYMBOLS[ch]
      else if (BOARD_LETTER_CAPS.has(ch)) symbols += 2
    }
    let words = 0; let letters = 0
    for (const word of rest.replace(/[^\p{L}\p{M}'’]+/gu, ' ').split(' ')) {
      if (!word) continue
      if ([...word].length <= 4 && (word === word.toUpperCase() || !/[aeiouy]/iu.test(word.normalize('NFD')))) letters += [...word].length
      else words += 1
    }
    const ms = (cjk + symbols) * BOARD_SYLLABLE_MS + digits * BOARD_DIGIT_MS + words * BOARD_WORD_MS + letters * BOARD_LETTER_MS + pauses
    return Math.round(ms / Math.max(0.5, Math.min(2, rate || 1)))
  }

  // Same sentence rules as DSH: never split inside a formula, keep closing
  // quotes with their sentence, and treat a newline as a sentence break.
  function captionSentences(value) {
    const source = String(value ?? '')
    const out = []
    let current = ''
    const SENTENCE_END = new Set(['。', '！', '？', '!', '?', '；', ';'])
    const CLOSERS = new Set(['”', '’', '」', '』', '）', ')', '】', ']', '"', "'", '…'])
    const flush = () => { const sentence = current.trim(); if (sentence) out.push(sentence); current = '' }
    let last = 0
    const plain = (textValue) => {
      const chars = [...textValue]
      for (let index = 0; index < chars.length; index += 1) {
        const ch = chars[index]
        if (ch === '\n') { flush(); continue }
        current += ch
        const stop = ch === '.' && (index + 1 === chars.length || (/\s/u.test(chars[index + 1]) && /[\p{Lu}\p{Lo}]/u.test(chars[index + 2] ?? '')))
        if (!SENTENCE_END.has(ch) && !stop) continue
        while (index + 1 < chars.length && (SENTENCE_END.has(chars[index + 1]) || CLOSERS.has(chars[index + 1]))) current += chars[++index]
        flush()
      }
    }
    for (const match of source.matchAll(/\$[^$\n]+\$/gu)) {
      plain(source.slice(last, match.index))
      current += match[0]
      last = match.index + match[0].length
    }
    plain(source.slice(last))
    flush()
    return out
  }

  function boardOpVisibleLength(op) {
    const type = op?.t
    if (type === 'title' || type === 'h' || type === 'p' || type === 'note') return String(op.text || '').length
    if (type === 'math') return Math.min(80, String(op.tex || '').length)
    if (type === 'list') return (op.items || []).join(' ').length
    if (type === 'table') return (op.rows || [[], []]).flat().join(' ').length / 2
    if (type === 'code') return Math.min(400, String(op.code || '').length / 2)
    return 60
  }

  function estimateWriteMs(op) {
    if (op.t === 'col' || op.t === 'page') return 0
    if (op.t === 'mark' || op.t === 'missing') return 600
    if (op.t === 'svg' || op.t === 'chart' || op.t === 'plot' || op.t === 'anim') return 2200
    return Math.min(7000, Math.max(450, boardOpVisibleLength(op) * 55))
  }

  function syncOpOwners(step, count) {
    const ops = stepOperations(step)
    if (!step?.say || !ops.some((op) => Number.isInteger(op?.at))) return null
    const last = Math.max(0, count - 1)
    return ops.map((op) => Math.min(Number.isInteger(op?.at) ? op.at : 0, last))
  }

  function sentenceAtFraction(lengths, fraction) {
    const total = lengths.reduce((sum, n) => sum + n, 0)
    if (lengths.length < 2 || total <= 0) return 0
    let passed = 0
    for (let index = 0; index < lengths.length; index += 1) {
      passed += lengths[index]
      if (fraction * total < passed) return index
    }
    return lengths.length - 1
  }

  function syncStepTiming(step, { rate = 1, sentenceMs } = {}) {
    const ops = stepOperations(step).map(normalizeBoardOp)
    const sentences = Array.isArray(sentenceMs) && sentenceMs.length ? sentenceMs : null
    const speak = sentences ? sentences.reduce((a, b) => a + b, 0) : estimateSpeechMs(step.say, rate)
    const writes = ops.map(estimateWriteMs)
    const owners = sentences ? syncOpOwners(step, sentences.length) : null
    let scaled
    if (owners) {
      const stretch = sentences.reduce((a, b) => a + b, 0) > 0 ? speak / sentences.reduce((a, b) => a + b, 0) : 1
      const starts = []; let passed = 0
      for (const length of sentences) { starts.push(passed * stretch); passed += length }
      scaled = writes.slice()
      for (let first = 0; first < owners.length;) {
        let end = first
        while (end < owners.length && owners[end] === owners[first]) end += 1
        const until = end < owners.length ? starts[owners[end]] : speak
        const rawSum = writes.slice(first, end).reduce((a, b) => a + b, 0)
        const scale = rawSum > 0 ? Math.min(1.6, Math.max(0.35, (Math.max(1, until - starts[owners[first]]) * BOARD_WRITE_LEAD) / rawSum)) : 1
        for (let index = first; index < end; index += 1) scaled[index] = Math.round(writes[index] * scale)
        first = end
      }
    } else {
      const writeTotal = writes.reduce((a, b) => a + b, 0)
      const target = speak > 0 ? speak * BOARD_WRITE_LEAD : writeTotal
      const scale = writeTotal > 0 && target > 0 ? Math.min(1.6, Math.max(0.35, target / writeTotal)) : 1
      scaled = writes.map((v) => Math.round(v * scale))
    }
    return { speechMs: speak, writeMs: scaled, owners }
  }

  function stopSyncVoice() {
    // Call cancel() ourselves (guarded): some environments lack it and some
    // throw, either of which must never break navigation or rendering.
    try { if (typeof speechSynthesis !== 'undefined' && speechSynthesis) speechSynthesis.cancel() } catch { /* ignore */ }
  }

  // Stop everything and forget the current playback run.
  function stopPlayback() {
    playbackSeq += 1
    if (playbackRaf !== null) { try { cancelAnimationFrame(playbackRaf) } catch { /* ignore */ } playbackRaf = null }
    clearInterval(playbackTimer); playbackTimer = null
    clearTimeout(playbackFinishTimer); playbackFinishTimer = null
    playbackRun = null
    state.playing = false
    state.syncPlay = null
    state.syncSentence = 0
    stopSyncVoice()
    updatePlayButton()
  }

  function updatePlayButton() {
    const button = $('#play-step')
    if (!button) return
    button.textContent = state.playing ? '⏸ 暂停' : '▶ 播放'
  }

  function setCaptionSentence(sentenceIndex) {
    const captionBar = $('#caption-bar')
    const run = playbackRun
    if (!captionBar || !run) return
    const idx = Math.max(0, Math.min(run.sentences.length - 1, sentenceIndex))
    const line = run.sentences[idx] || ''
    captionBar.replaceChildren()
    appendRich(captionBar, line || (run.step?.say || ''))
  }

  // Mark which op is being written right now, so CSS can show the pencil/dim
  // state on the freshly written block without rebuilding the board.
  function markWritingOp() {
    const body = $('#board-body')
    if (!body) return
    const sync = state.syncPlay
    const targetId = sync && sync.writingId ? sync.writingId : ''
    for (const el of body.querySelectorAll('.aha-op[data-writing="true"]')) {
      if (!targetId || el.dataset.op !== targetId) el.removeAttribute('data-writing')
    }
  }

  function revealRunFrame(run) {
    if (!run || run.seq !== playbackSeq) return
    const total = run.writeMs.reduce((a, b) => a + b, 0)
    const mean = total / Math.max(1, run.sentences.length)
    // How far through the narration the player believes it is: real voice
    // progress when the voice reports sentences, otherwise the step clock.
    let sentence = 0
    const speakTotal = run.sentenceMs.reduce((a, b) => a + b, 0) || mean
    if (!run.voiceDone && run.elapsedMs() > speakTotal * (run.exactSentence ? 1.8 : 1.15) + 1500) {
      // The voice is not reporting progress (no events, or it stalled). Fall
      // back to the step clock instead of leaving the lesson hanging forever.
      run.silent = true
      run.voiceDone = true
    }
    if (run.voiceDone) {
      sentence = Math.max(0, run.sentences.length - 1)
    } else if (run.exactSentence) {
      sentence = Math.min(run.sentences.length - 1, run.heardSentence)
    } else {
      sentence = sentenceAtFraction(run.sentenceMs.map((v) => Math.max(1, v)), run.elapsedMs() / Math.max(1, speakTotal))
    }
    const reached = run.voiceDone && !run.silent ? Infinity : sentence
    // A step without "at" hints writes on the step clock in order.
    let op = 0
    let progress = 0
    if (run.owners) {
      // How much of the allowed writing has been earned at the clock rate.
      let allowed = 0
      let cap = 0
      while (allowed < run.writeMs.length && run.owners[allowed] <= reached) { cap += run.writeMs[allowed]; allowed += 1 }
      const delta = Math.max(0, run.elapsedMs() - run.lastWrittenAt)
      run.lastWrittenAt = run.elapsedMs()
      run.written = Math.min(cap, Math.max(run.written, run.written + delta * (run.written < cap ? BOARD_CATCH_UP : 1)))
      let acc = 0
      op = run.writeMs.length
      for (let i = 0; i < run.writeMs.length; i += 1) {
        if (run.written < acc + run.writeMs[i]) { op = i; progress = run.writeMs[i] ? (run.written - acc) / run.writeMs[i] : 1; break }
        acc += run.writeMs[i]
      }
    } else {
      const clock = run.elapsedMs()
      let acc = 0
      op = run.writeMs.length
      for (let i = 0; i < run.writeMs.length; i += 1) {
        if (clock < acc + run.writeMs[i]) { op = i; progress = run.writeMs[i] ? (clock - acc) / run.writeMs[i] : 1; break }
        acc += run.writeMs[i]
      }
    }
    const changed = run.shownOp !== op || Math.abs(run.shownProgress - progress) > 0.01 || run.shownSentence !== sentence || run.shownRevealed !== run.revealed
    run.shownOp = op
    run.shownProgress = Math.max(0, Math.min(1, progress))
    run.shownSentence = sentence
    run.shownRevealed = run.revealed
    state.syncSentence = sentence
    const activeOp = op < run.ops.length ? run.ops[op] : null
    state.syncPlay = {
      index: run.index, op, progress: Math.max(0, Math.min(1, progress)),
      reveal: run.revealed, sentence, owners: run.owners, writeMs: run.writeMs,
      writingId: activeOp && progress < 1 ? (activeOp.id || '') : '',
      now: run.owners && (state.playing || state.syncPlay?.paused) ? run.owners.map((o, i) => (i <= op && o === sentence ? run.ops[i]?.id : null)).filter(Boolean) : [],
    }
    if (changed) {
      setCaptionSentence(sentence)
      renderBoard()
      markWritingOp()
    }
    const written = op >= run.writeMs.length
    if (written && (run.voiceDone || run.silent)) {
      run.finishAt ??= run.elapsedMs() + BOARD_STEP_GAP_MS
      if (run.elapsedMs() >= run.finishAt) { finishSyncStep(run); return }
    }
    if (state.playing && run.seq === playbackSeq) playbackRaf = requestAnimationFrame(() => revealRunFrame(run))
  }

  function finishSyncStep(run) {
    if (!run || run.seq !== playbackSeq) return
    state.revealedOps = Number.POSITIVE_INFINITY
    const step = run.step
    const check = step?.check
    state.playing = false
    state.syncPlay = null
    updatePlayButton()
    renderBoard()
    if (check && !checkAlreadyAnswered(state.session, check.id)) {
      // DSH waits on the check; the learner answers it here. Finishing the
      // writing reveals the check card; it then stays until answered.
      return
    }
    // Automatically move on when the voice and the writing have both finished,
    // like a teacher continuing to the next point.
    autoAdvanceAfterNarration(run)
  }

  function checkAlreadyAnswered(session, checkId) {
    if (!session || !checkId) return false
    const answers = Array.isArray(session.answers) ? session.answers : []
    return answers.some((a) => a && a.checkId === checkId)
  }

  async function autoAdvanceAfterNarration(run) {
    if (!state.session || state.session.session.state === 'completed') return
    if (run.index !== state.session.session.currentIndex) return
    if (run.seq !== playbackSeq) return
    const check = state.session.currentStep?.check
    if (check && !checkAlreadyAnswered(state.session, check.id)) return
    try {
      const view = await call('teacher.session_advance', {
        sessionId: state.session.session.id, delta: 1,
        expectedIndex: state.session.session.currentIndex,
        requireCheckComplete: true,
      })
      if (signal.aborted || run.seq !== playbackSeq) return
      state.session = view
      state.checkKey = ''; state.choice = null; state.hintsUsed = 0; state.hintsShown = 0
      state.checkExplanation = ''
      state.revealedOps = 0
      renderBoard()
      await refreshAll()
      if (run.seq === playbackSeq && state.session?.currentStep && state.session.session.state !== 'completed') beginPlayback(true)
    } catch (error) {
      if (run.seq === playbackSeq) {
        const message = error?.message || ''
        if (/check before advancing/i.test(message)) { renderBoard(); return }
        showToast(message)
      }
    }
  }

  // After a check is answered at the end of a narrated step, continue the
  // lesson like DSH's player.answer(checkId): advance and keep playing.
  async function continueAfterCheck(answeredCorrectly) {
    if (!state.session || state.session.session.state === 'completed') return
    const step = state.session.currentStep
    if (!step?.check) return
    if (!answeredCorrectly) return
    if (!state.autoPlay) return
    const seq = playbackSeq
    stopPlayback()
    try {
      const view = await call('teacher.session_advance', {
        sessionId: state.session.session.id, delta: 1,
        expectedIndex: state.session.session.currentIndex,
        requireCheckComplete: true,
      })
      if (signal.aborted || seq !== playbackSeq) return
      state.session = view
      state.checkKey = ''; state.choice = null; state.hintsUsed = 0; state.hintsShown = 0
      state.checkExplanation = ''
      state.revealedOps = 0
      renderBoard()
      await refreshAll()
      if (seq === playbackSeq && state.session?.currentStep && state.session.session.state !== 'completed') beginPlayback(true)
    } catch (error) {
      const message = error?.message || ''
      if (!/check before advancing/i.test(message)) showToast(message)
    }
  }

  function startSyncVoice(run, withVoice) {
    if (!withVoice || state.voiceEngine === 'off' || state.muted) {
      run.silent = true; run.voiceDone = true; return
    }
    const hasSynth = typeof globalThis.speechSynthesis !== 'undefined' && globalThis.speechSynthesis !== null
    if (!hasSynth || !('SpeechSynthesisUtterance' in globalThis)) { run.silent = true; run.voiceDone = true; return }
    try {
      run.speakIndex = 0
      let endedCount = 0
      const speakNext = () => {
        if (run.seq !== playbackSeq) return
        if (run.speakIndex >= run.sentences.length) { run.voiceDone = true; return }
        const idx = run.speakIndex
        const utterance = new SpeechSynthesisUtterance(run.sentences[idx])
        utterance.lang = state.session?.lesson?.language || 'zh-CN'
        utterance.rate = Math.max(0.5, Math.min(2, Number(run.rate || 1)))
        utterance.onstart = () => { if (run.seq !== playbackSeq) return; run.heardSentence = idx; run.exactSentence = true }
        utterance.onend = () => {
          if (run.seq !== playbackSeq) return
          endedCount += 1; run.speakIndex = idx + 1
          speakNext()
        }
        utterance.onerror = () => {
          if (run.seq !== playbackSeq || run.silent) return
          run.silent = true
          if (run.speakIndex === 0) showToast('本地语音未能播放，板书仍会继续显示。')
        }
        run.utterances.push(utterance)
        speechSynthesis.speak(utterance)
      }
      speakNext()
      if (run.sentences.length === 0) run.voiceDone = true
    } catch {
      run.silent = true; run.voiceDone = true
      showToast('当前环境不支持本地语音，已切换为板书播放。')
    }
  }

  function beginPlayback(withVoice = true) {
    if (signal.aborted || !state.session?.currentStep) return
    if (state.playing) {
      // Pause: keep the board where it is and stop the voice.
      state.playing = false
      if (playbackRaf !== null) { try { cancelAnimationFrame(playbackRaf) } catch { /* ignore */ } playbackRaf = null }
      stopSyncVoice()
      if (playbackRun) { playbackRun.elapsedBefore = playbackRun.elapsedMs(); playbackRun.pausedAt = performance.now() }
      if (state.syncPlay) state.syncPlay.paused = true
      updatePlayButton()
      return
    }
    const step = state.session.currentStep
    const ops = stepOperations(step)
    const sentences = captionSentences(step.say || '')
    const narrations = sentences.length ? sentences : [String(step.say || '')]
    // Resume if we paused inside the same step.
    const resumeRun = playbackRun && state.syncPlay?.paused && playbackRun.step?.id === step.id ? playbackRun : null
    if (resumeRun) {
      resumeRun.pausedAt = null
      resumeRun.startedAt = performance.now()
      resumeRun.lastWrittenAt = resumeRun.elapsedMs()
      if (!resumeRun.silent && !resumeRun.voiceDone) {
        let idx = resumeRun.speakIndex || 0
        try { speechSynthesis.resume() } catch { /* ignore */ }
      }
      state.playing = true
      if (state.syncPlay) state.syncPlay.paused = false
      updatePlayButton()
      playbackRaf = requestAnimationFrame(() => revealRunFrame(resumeRun))
      return
    }
    stopPlayback()
    const seq = ++playbackSeq
    const rate = Number($('#speed')?.value) || 1
    const sentenceMs = narrations.map((s) => estimateSpeechMs(s, rate))
    const timing = syncStepTiming(step, { rate, sentenceMs })
    const owners = timing.owners
    const run = {
      seq, index: state.session.session.currentIndex, step, ops: ops.map(normalizeBoardOp), sentences: narrations,
      owners, writeMs: timing.writeMs, rate, sentenceMs,
      startedAt: performance.now(), elapsedBefore: 0, pausedAt: null,
      elapsedMs() { return this.elapsedBefore + (this.pausedAt == null ? performance.now() - this.startedAt : 0) },
      voiceDone: !step.say, exactSentence: false, heardSentence: 0, silent: !step.say, speakIndex: 0, utterances: [],
      written: 0, lastWrittenAt: 0, finishAt: null,
      revealed: 0, shownOp: -1, shownProgress: -1, shownSentence: -1, shownRevealed: -1,
    }
    run.lastWrittenAt = run.elapsedMs()
    playbackRun = run
    state.playing = true
    state.revealedOps = 0
    state.syncPlay = { index: run.index, op: 0, progress: 0, reveal: 0, sentence: 0, owners, writeMs: run.writeMs, now: [] }
    state.syncSentence = 0
    updatePlayButton()
    setCaptionSentence(0)
    if (ops.length === 0) {
      // Pure narration step: wait for the voice, then move on.
      finishSyncStep({ ...run, writeMs: [0], ops: [] })
      if (run.silent) run.voiceDone = true
    }
    if (step.say) startSyncVoice(run, withVoice)
    else { run.voiceDone = true; run.silent = true }
    playbackRaf = requestAnimationFrame(() => revealRunFrame(run))
  }
  async function exportLesson(lessonId = state.session?.session?.lessonId) {
    if (!lessonId) return showToast('先打开一门课')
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
  }

  async function readAttachmentFiles(files) {
    const rawFiles = Array.from(files || []).slice(0, 10)
    const selected = []
    for (const file of rawFiles) {
      const entry = { name: file.name, size: file.size, type: file.type || 'text/plain', text: '' }
      if (file.size <= 250000 && (/^text\//.test(file.type) || /\.(txt|md|csv|json|html|xml|tex)$/i.test(file.name))) {
        try { entry.text = (await file.text()).slice(0, 200000) } catch { entry.text = '' }
      }
      selected.push(entry)
    }
    state.attachments = selected
    state.attachmentFiles = rawFiles
    const note = $('#attachment-note')
    note.textContent = selected.length ? selected.map((file) => file.name).join('、') : '文本资料会随学习需求一起交给老师'
  }

  function jobLabel(status) {
    return { running: '进行中', completed: '已完成', failed: '生成失败', canceled: '已取消', interrupted: '已中断，可继续', superseded: '已由新任务接管' }[status] || status || '任务状态'
  }

  function jobProgressPercent(job) {
    if (!job) return 0
    if (job.status === 'completed') return 100
    if (!job.total || job.total <= 0) return 8
    return Math.max(6, Math.min(100, Math.round((Number(job.done) || 0) / job.total * 100)))
  }

  function jobElapsedLabel(job) {
    if (!job) return ''
    if (Number.isFinite(job.startedAt) && job.status === 'running') {
      return `${Math.max(0, Math.round((Date.now() - job.startedAt) / 1000))}s`
    }
    if (job.elapsedMs) return `${Math.max(1, Math.round(job.elapsedMs / 1000))}s`
    return ''
  }

  function currentJobPanelHost() {
    if (state.view === 'course') return $('#course-job-panel') || $('#handoff-note')
    if (state.view === 'home') return $('#home-job-panel') || $('#handoff-note')
    return $('#global-job-panel') || $('#handoff-note') || $('#course-job-panel')
  }

  function renderJobPanel(container = currentJobPanelHost()) {
    if (!container) return
    const job = state.job
    const allHosts = [$('#handoff-note'), $('#course-job-panel'), $('#home-job-panel'), $('#global-job-panel'), $('#paper-create-job')].filter(Boolean)
    if (!job || !job.id || job.status === 'completed') {
      for (const host of allHosts) {
        host.hidden = true
        clear(host)
      }
      return
    }
    for (const host of allHosts) {
      if (host !== container) {
        host.hidden = true
        clear(host)
      }
    }
    container.dataset.role = 'job-panel'
    container.hidden = false
    clear(container)
    container.className = `handoff-note job-panel ${job.status || 'running'}`
    const head = node('div', 'job-head')
    const copy = node('div', 'job-copy')
    copy.appendChild(node('strong', '', job.label || jobLabel(job.status)))
    const phaseLine = [job.phase ? `阶段 ${job.phase}` : '', job.total ? `${job.done || 0}/${job.total}` : '', jobElapsedLabel(job), job.retryCount ? `自动续跑 ${job.retryCount}/${job.retryLimit || 2}` : ''].filter(Boolean).join(' · ')
    if (phaseLine) copy.appendChild(node('span', 'job-meta', phaseLine))
    head.appendChild(copy)
    const status = node('span', `status-badge job-status ${job.status || 'running'}`, jobLabel(job.status))
    head.appendChild(status)
    container.appendChild(head)
    const track = node('div', 'progress-track job-track')
    const fill = node('div', 'progress-fill')
    fill.style.width = `${jobProgressPercent(job)}%`
    track.appendChild(fill)
    container.appendChild(track)
    const preview = job.preview && typeof job.preview === 'object' ? job.preview : null
    if (preview && (preview.title || preview.units?.length || preview.unit || preview.lessonCount || preview.plannedLessons)) {
      const previewBox = node('div', 'job-preview')
      if (preview.title) previewBox.appendChild(node('strong', '', preview.title))
      if (preview.unit) previewBox.appendChild(node('span', '', `刚刚完成：${preview.unit}`))
      const parts = []
      if (Array.isArray(preview.units) && preview.units.length) parts.push(`${preview.units.length} 个单元：${preview.units.slice(0, 4).join('、')}${preview.units.length > 4 ? '…' : ''}`)
      if (preview.expandedUnits !== undefined) parts.push(`已展开 ${preview.expandedUnits}/${preview.units?.length || job.total || 0}`)
      if (preview.plannedLessons) parts.push(`计划约 ${preview.plannedLessons} 讲`)
      else if (preview.lessonCount) parts.push(`约 ${preview.lessonCount} 讲`)
      if (parts.length) previewBox.appendChild(node('span', 'muted tiny', parts.join(' · ')))
      container.appendChild(previewBox)
    }
    if (job.partial && String(job.partial).trim()) {
      const partial = node('pre', 'job-partial')
      partial.textContent = String(job.partial).slice(-900)
      container.appendChild(partial)
    }
    if (job.error) container.appendChild(node('p', 'job-error', job.error))
    const actions = node('div', 'job-actions')
    if (job.status === 'running') {
      const cancel = node('button', 'btn small', '停止生成')
      cancel.type = 'button'
      cancel.addEventListener('click', () => withBusy(cancel, () => cancelCurrentJob(job)))
      actions.appendChild(cancel)
    } else if (['interrupted', 'failed', 'canceled'].includes(job.status)) {
      const resume = node('button', 'btn small primary', '继续生成')
      resume.type = 'button'
      resume.addEventListener('click', () => withBusy(resume, () => resumeJob(job)))
      actions.appendChild(resume)
    }
    if (job.status === 'completed' && job.courseId) {
      const open = node('button', 'btn small', '打开课程')
      open.type = 'button'
      open.addEventListener('click', () => withBusy(open, () => openCourse(job.courseId)))
      actions.appendChild(open)
    }
    if (actions.children.length) container.appendChild(actions)
    if (job.status === 'running') {
      if (state.jobTimer) clearTimeout(state.jobTimer)
      state.jobTimer = setTimeout(() => {
        if (state.job?.status === 'running' && state.job?.id === job.id) renderJobPanel()
      }, 1000)
    }
  }

  function mergeJobData(base, event) {
    if (!event || typeof event !== 'object') return base
    const data = event.data && typeof event.data === 'object' ? event.data : (event.job && typeof event.job === 'object' ? event.job : event)
    const next = { ...base, ...data }
    next.id = data.id || data.jobId || base.id
    next.courseId = data.courseId || base.courseId
    next.kind = data.kind || base.kind
    if (data.preview && typeof data.preview === 'object') next.preview = { ...(base.preview || {}), ...data.preview }
    if (data.partial !== undefined) next.partial = String(data.partial)
    return next
  }

  function applyJobEvent(jobId, event) {
    if (!event || typeof event !== 'object') return
    const eventName = String(event.event || '')
    if (eventName === 'delta') return
    if (eventName && !eventName.startsWith('job.')) return
    const rawData = event.data && typeof event.data === 'object' ? event.data : event
    if (rawData.jobId && jobId && rawData.jobId !== jobId) return
    if (event.jobId && jobId && event.jobId !== jobId) return
    const resolvedId = rawData.jobId || event.jobId || jobId || (rawData.job && rawData.job.id) || state.job?.id
    const base = state.job && (!resolvedId || state.job.id === resolvedId) ? state.job : { id: resolvedId, courseId: rawData.courseId || '', kind: rawData.kind || '' }
    const next = mergeJobData(base, event)
    if (!next.id) next.id = resolvedId || `job-${Date.now()}`
    if (!next.status) next.status = eventName === 'job.done' ? 'completed' : 'running'
    if (next.status === 'running' && !Number.isFinite(next.startedAt)) next.startedAt = Date.now()
    state.job = next
    renderJobPanel()
  }

  function updateExpandingCourse(result, options = {}) {
    if (result?.course) {
      state.course = result.course
      const index = state.courses.findIndex((item) => item.id === result.course.id)
      if (index >= 0) state.courses[index] = result.course
      else state.courses = [result.course, ...state.courses]
      const skeleton = result.course.skeleton || state.course.skeleton || []
      const remaining = Math.max(0, skeleton.length - (result.course.units?.length || 0))
      const finished = Boolean(result.complete || remaining <= 0)
      const keepRunning = Boolean(options.keepRunning) && !finished
      const stageDone = Number.isFinite(Number(result.done))
        ? Number(result.done)
        : Math.max(0, (Number(result.total) || skeleton.length) - remaining)
      const unitTitle = result.unit || result.course.units?.[Math.max(0, stageDone - 1)]?.title || ''
      state.job = {
        ...(state.job || {}),
        id: result.job?.id || state.job?.id || `expand-${result.course.id}`,
        kind: 'expand', courseId: result.course.id,
        status: finished ? 'completed' : (keepRunning ? 'running' : 'completed'),
        phase: finished ? 'done' : 'expand',
        done: stageDone,
        total: Number(result.total) || skeleton.length || 0,
        elapsedMs: result.job?.elapsedMs || state.job?.elapsedMs || 0,
        error: result.error || '',
        label: finished ? '课程蓝图已全部展开' : `第 ${stageDone}/${Number(result.total) || skeleton.length} 单元已完成`,
        preview: {
          title: result.course.title, unit: unitTitle,
          units: skeleton.map((unit) => unit.title || '未命名单元'),
          expandedUnits: result.course.units?.length || 0, plannedLessons: result.course.totalLessons || 0,
        },
      }
      renderJobPanel()
      if (state.view === 'course') renderCourseDetail()
    }
  }

  async function expandSystemCourse(courseId, maxUnits = 1) {
    let expanded = 0
    let requestJobId = ''
    while (true) {
      if (signal.aborted) return { ok: false, canceled: true }
      const before = state.course?.id === courseId ? state.course : null
      const skeleton = before?.skeleton || []
      const done = before?.units?.length || 0
      if (skeleton.length && done >= skeleton.length) {
        state.job = { ...(state.job || {}), id: state.job?.id || `expand-${courseId}`, courseId, kind: 'expand', status: 'completed', phase: 'done', label: '课程蓝图已全部展开', done, total: skeleton.length }
        renderJobPanel()
        return { ok: true, course: before, complete: true }
      }
      const controller = new AbortController()
      state.jobAbort = controller
      state.job = {
        ...(state.job || {}), id: state.job?.id || `expand-${courseId}`, courseId, kind: 'expand', status: 'running',
        phase: 'expand', done, total: skeleton.length || 1, label: `正在逐单元展开（${done + 1}/${skeleton.length || '?'}）`,
        startedAt: Date.now(), partial: '', error: '', retryCount: 0, retryLimit: 2, preview: { title: before?.title || '', units: skeleton.map((unit) => unit.title), expandedUnits: done },
      }
      renderJobPanel()
      let result = null
      try {
        // Give the one-unit request its own id so its progress panel matches
        // events and job_cancel can still target the active persisted job.
        requestJobId = `expand-${courseId}-${done + 1}-${Date.now()}`
        state.job = { ...state.job, id: requestJobId }
        renderJobPanel()
        result = await retryTransientJob(async () => {
          const response = await call('teacher.craft_expand', { courseId }, {
            signal: controller.signal,
            onEvent: (event) => applyJobEvent(null, event),
          })
          if (response?.ok === false && isTransientJobError(new Error(response.error || ''))) throw new Error(response.error || '单元展开连接已中断')
          return response
        }, {
          attempts: 2,
          signal: controller.signal,
          onRetry: (attempt) => {
            state.job = { ...(state.job || {}), status: 'running', phase: 'retrying', retryCount: attempt, retryLimit: 2, error: '', label: `模型响应较慢，正在自动继续第 ${done + 1}/${skeleton.length || '?'} 单元（${attempt}/2）` }
            renderJobPanel()
          },
        })
      } catch (error) {
        if (signal.aborted) return { ok: false, canceled: true }
        if (controller.signal.aborted) {
          state.job = { ...(state.job || {}), status: 'canceled', label: '已取消展开，已完成单元已保存', error: '已停止生成' }
          renderJobPanel()
          return { ok: false, canceled: true }
        }
        throw error
      }
      if (signal.aborted) return { ok: false, canceled: true }
      if (result?.job) {
        state.job = { ...(state.job || {}), ...result.job, preview: result.job.preview || state.job?.preview, startedAt: Date.now() }
      }
      if (!result?.ok) {
        if (result?.job) state.job = { ...(state.job || {}), ...result.job, preview: result.job.preview || state.job?.preview }
        renderJobPanel()
        return result
      }
      const batchWillContinue = maxUnits <= 0 || expanded + 1 < maxUnits
      const moreUnits = !(result.complete || result.remaining === 0)
      updateExpandingCourse(result, { keepRunning: moreUnits && batchWillContinue })
      expanded += 1
      if (result.complete || result.remaining === 0) {
        state.job = { ...(state.job || {}), status: 'completed', phase: 'done', label: '课程蓝图已全部展开', done: result.done, total: result.total }
        renderJobPanel()
        return result
      }
      if (maxUnits > 0 && expanded >= maxUnits) return result
    }
  }

  async function cancelCurrentJob(job = state.job) {
    if (!job?.id) return
    try {
      const jobId = String(job.id)
      // Server-created ids are "job_..." / "job-..." random record ids. Any
      // id synthesized by the UI can only be resolved by course + kind while
      // its request is in flight.
      const isPersistedId = /^job[-_]/.test(jobId)
      const params = isPersistedId
        ? { jobId }
        : { courseId: job.courseId || '', kind: job.kind || '' }
      // Let the service resolve an in-flight job by course + kind when the UI
      // only has its optimistic id before the first progress event arrives.
      const result = await call('teacher.job_cancel', params)
      if (signal.aborted) return
      if (result?.job) {
        state.job = { ...(state.job || {}), ...result.job, status: result.canceling ? 'canceled' : result.job.status, label: result.canceling ? '正在停止生成' : (result.job.label || '已取消') }
        renderJobPanel()
      }
    } catch (error) {
      if (!signal.aborted) showToast(`停止失败：${error.message}`)
    }
    if (state.jobAbort && !state.jobAbort.signal.aborted) state.jobAbort.abort()
    showToast('已停止当前生成，已完成内容已保存。')
  }

  function parseRawResult(raw) {
    if (typeof raw !== 'string' || !raw.trim()) return raw
    try { return JSON.parse(raw) } catch { return raw }
  }

  function extractJobResult(result) {
    if (!result) return null
    if (result.complete && result.job?.result) return parseRawResult(result.job.result)
    if (result.result && typeof result.result === 'object') return result.result
    if (result.job?.result) return parseRawResult(result.job.result)
    return result
  }

  function jobResultOf(res) {
    const direct = extractJobResult(res)
    return direct || res
  }

  async function runDurableJob(method, params, options = {}) {
    if (state.jobAbort && !state.jobAbort.signal.aborted) state.jobAbort.abort()
    const controller = new AbortController()
    state.jobAbort = controller
    const queued = await call(method, { ...params, async: true })
    if (signal.aborted) return null
    if (queued?.ok === false) throw new Error(queued.error || '生成任务未能创建')
    const job = queued?.job
    if (!job?.id) {
      // Compatibility with hosts/mocks that still answer synchronously.
      if (queued && (queued.item || queued.id || queued.cards || queued.lesson || queued.paper || queued.course || queued.ok === true)) return jobResultOf(queued)
      throw new Error('生成任务没有返回可继续的任务 ID')
    }
    state.job = { ...job, status: 'running', phase: job.phase || 'queued', startedAt: Date.now(), partial: '', error: '' }
    renderJobPanel()
    try {
      let activeJobId = job.id
      const result = await retryTransientJob(async () => {
        const response = await call('teacher.job_resume', { jobId: activeJobId }, {
          signal: controller.signal,
          onEvent: (event) => {
            const rawId = event?.data?.jobId || event?.jobId
            if (rawId && /^job[-_]/.test(String(rawId))) activeJobId = String(rawId)
            applyJobEvent(activeJobId, event)
          },
        })
        if (response?.ok === false && isTransientJobError(new Error(response.error || ''))) throw new Error(response.error || '生成连接已中断')
        return response
      }, {
        attempts: 2,
        signal: controller.signal,
        onRetry: (attempt) => {
          state.job = { ...(state.job || {}), id: activeJobId, status: 'running', phase: 'retrying', retryCount: attempt, retryLimit: 2, error: '', label: `模型响应较慢，正在自动继续生成（${attempt}/2）` }
          renderJobPanel()
        },
      })
      if (signal.aborted) return null
      if (result?.ok === false) { state.job = { ...(state.job || {}), ...result.job, status: 'failed', error: result.error || '生成失败' }; renderJobPanel(); throw new Error(result.error || '生成失败') }
      state.job = { ...(state.job || {}), ...(result?.job || {}), status: 'completed', label: options.doneLabel || '已完成' }
      renderJobPanel()
      return jobResultOf(result)
    } catch (error) {
      if (signal.aborted) return null
      if (controller.signal.aborted || error?.name === 'AbortError') {
        state.job = { ...(state.job || {}), status: 'canceled', label: '已取消生成，进度已保留', error: '已停止生成' }
        renderJobPanel()
        return null
      }
      state.job = { ...(state.job || {}), status: 'failed', label: '生成失败', error: error.message }
      renderJobPanel()
      throw error
    } finally {
      if (state.jobAbort === controller) state.jobAbort = null
    }
  }

  async function resumeJobOnce(job = state.job) {
    if (!job?.id) return null
    const controller = new AbortController()
    state.jobAbort = controller
    state.job = { ...job, status: 'running', phase: 'resuming', label: '正在继续未完成的生成', error: '', startedAt: Date.now() }
    renderJobPanel()
    try {
      let activeJobId = job.id
      const result = await retryTransientJob(async () => {
        const targetId = state.job?.id && /^job[-_]/.test(String(state.job.id)) ? state.job.id : activeJobId
        const params = /^job[-_]/.test(String(targetId))
          ? { jobId: targetId }
          : { courseId: job.courseId || '', kind: job.kind || '' }
        const response = await call('teacher.job_resume', params, {
          signal: controller.signal,
          onEvent: (event) => {
            const rawId = event?.data?.jobId || event?.jobId
            if (rawId && /^job[-_]/.test(String(rawId))) activeJobId = String(rawId)
            applyJobEvent(activeJobId, event)
          },
        })
        if (response?.ok === false && isTransientJobError(new Error(response.error || ''))) throw new Error(response.error || '继续生成连接已中断')
        return response
      }, {
        attempts: 2,
        signal: controller.signal,
        onRetry: (attempt) => {
          state.job = { ...(state.job || job), id: activeJobId, status: 'running', phase: 'retrying', retryCount: attempt, retryLimit: 2, error: '', label: `模型响应较慢，正在自动继续生成（${attempt}/2）` }
          renderJobPanel()
        },
      })
      if (result?.job) state.job = { ...(state.job || job), ...result.job, preview: result.job.preview || state.job?.preview }
      if (result?.course) state.course = result.course
      return result
    } catch (error) {
      if (signal.aborted) return null
      if (controller.signal.aborted) {
        state.job = { ...(state.job || {}), status: 'canceled', label: '已取消继续生成', error: '已停止生成' }
        renderJobPanel()
        return null
      }
      state.job = { ...(state.job || {}), status: 'failed', label: '继续生成失败', error: error.message }
      renderJobPanel()
      throw error
    } finally {
      if (state.jobAbort === controller) state.jobAbort = null
    }
  }

  async function resumeJob(job = state.job) {
    if (!job?.id) return
    try {
      const result = await resumeJobOnce(job)
      if (!result) return
      await refreshAll()
      if (result?.ok === false) {
        showToast(result.error || '继续生成失败')
        return
      }
      // Resume may land on a completed skeleton or an unfinished system course.
      // Keep going through separate one-unit expand calls until the user stops
      // or every unit is persisted.
      if (result?.course?.status === 'skeleton' && (result.course.skeleton?.length || 0) > 0) {
        const expanded = await expandSystemCourse(result.course.id, 0)
        await refreshAll()
        if (state.course?.id === result.course.id) {
          state.courseTab = 'outline'
          if (state.view === 'course') renderCourseDetail()
        }
        if (expanded?.ok === false && !expanded.canceled) showToast(expanded.error || '继续展开失败')
        else showToast('已继续完成当前阶段。')
        return
      }
      if (result?.nextAction === 'expand' && result.course?.id) {
        await expandSystemCourse(result.course.id, 0)
        await refreshAll()
      }
      if (state.course?.status === 'blueprint' && state.view === 'course') renderCourseDetail()
      showToast('已继续完成生成。')
    } catch (error) {
      if (!signal.aborted) showToast(`继续生成失败：${error.message}`)
    }
  }

  function resetJobState() {
    if (state.jobAbort && !state.jobAbort.signal.aborted) state.jobAbort.abort()
    state.jobAbort = null
    state.job = null
    renderJobPanel()
  }

  async function submitHomeGoal(skipQuestions = false) {
    const goal = $('#home-goal').value.trim()
    if (!goal && !state.attachments.length) {
      $('#home-goal').focus()
      return showToast('先写下你想学的内容，或添加一份资料')
    }
    const mode = state.mode || 'course'
    if (mode === 'explain' || mode === 'solve' || mode === 'visualize') {
      state.assistMode = mode
      switchView('assist')
      $('#assist-input').value = goal
      return submitAssist()
    }
    if (mode === 'short') {
      switchView('shorts')
      $('#shorts-topic').value = goal
      return makeShort()
    }
    if (mode === 'digest') {
      switchView('library')
      const persisted = (state.library || []).filter((item) => item.persisted)
      if (persisted.length) return digestMaterial(persisted[0])
      return showToast('请先添加一份文本资料，再按“消化成速记”生成结构化摘要。')
    }
    const button = skipQuestions ? $('#home-skip') : $('#home-submit')
    const snapshot = { attachments: state.attachments, mode }
    const controller = new AbortController()
    state.jobAbort = controller
    state.job = {
      id: `start-${Date.now()}`, kind: 'start', status: 'running', phase: 'questions',
      done: 0, total: 2, label: mode !== 'course' || skipQuestions ? '正在准备课程蓝图' : '正在准备入学访谈',
      partial: '', preview: null, startedAt: Date.now(), error: '',
    }
    renderJobPanel()
    if (button) button.disabled = true
    try {
      const result = await call('teacher.craft_start', {
        goal, mode,
        webResearch: mode === 'course' ? Boolean(state.webResearch) : false,
        skipQuestions: Boolean(skipQuestions || mode !== 'course'),
        attachments: Array.isArray(snapshot.attachments) ? snapshot.attachments : [],
        idempotencyKey: `craft-${Date.now()}-${Math.random().toString(36).slice(2)}`,
      }, {
        signal: controller.signal,
        onEvent: (event) => applyJobEvent(null, event),
      })
      if (signal.aborted) return
      const course = result?.course
      if (!course?.id) throw new Error('没有返回已保存的课程草稿')
      if (result.job) state.job = { ...(state.job || {}), ...result.job, preview: result.job.preview || state.job?.preview }
      await refreshAll()
      if (result.available === false) {
        if (state.job) { state.job.status = 'completed'; state.job.label = '草稿已保存'; renderJobPanel() }
        state.intake = null
        switchView('courses')
        showToast(result.notice || '当前仅支持完整课程生成')
        return
      }
      if (Array.isArray(result.questions) && result.questions.length && !skipQuestions && mode === 'course') {
        saveHomeDraft('')
        if (state.job) { state.job.status = 'completed'; state.job.label = '访谈题已准备好'; state.job.done = 2; state.job.total = 2; renderJobPanel() }
        state.intake = {
          courseId: course.id, goal: goal || course.goal || course.title, questions: result.questions,
          answers: restoreIntakeAnswers(course), size: 'standard', timeline: 'balanced', weeklyMinutes: 180, deadline: '', busy: false,
        }
        state.course = course
        renderIntake()
        $('#intake-section')?.scrollIntoView?.({ behavior: 'smooth', block: 'start' })
        return
      }
      if (result.resume && result.userNeedsToAnswer === false) {
        state.intake = null
        renderIntake()
        await openCourse(course.id)
        return
      }
      if (result.ok === false) {
        showToast(result.error || '生成没有完成，草稿和进度已保存')
        await refreshAll()
        if (state.view === 'courses') renderCourses()
        return
      }
      state.intake = null
      renderIntake()
      saveHomeDraft('')
      // Home "skip" creates an intake draft and runs one small start job.
      // The UI then chooses the next explicit model stage (blueprint or skeleton).
      let current = result
      if ((result.job?.kind === 'questions' || result.job?.kind === 'start') && result.skipQuestions) {
        const skeletonJobId = `skeleton-${Date.now()}`
        state.job = {
          id: skeletonJobId, courseId: course.id, kind: 'skeleton', status: 'running',
          phase: 'skeleton', done: 0, total: 1, label: '正在设计课程骨架', partial: '', preview: null, startedAt: Date.now(), error: '',
        }
        renderJobPanel()
        const bpController = new AbortController()
        state.jobAbort = bpController
        try {
          current = await retryTransientJob(async () => {
            const response = await call('teacher.craft_skeleton', { courseId: course.id, size: 'standard', timeline: 'balanced', weeklyMinutes: 180 }, {
              signal: bpController.signal, onEvent: (event) => applyJobEvent(null, event),
            })
            if (response?.ok === false && isTransientJobError(new Error(response.error || ''))) throw new Error(response.error || '课程骨架连接已中断')
            return response
          }, {
            attempts: 2,
            signal: bpController.signal,
            onRetry: (attempt) => {
              state.job = { ...(state.job || {}), status: 'running', phase: 'retrying', retryCount: attempt, retryLimit: 2, error: '', label: `模型响应较慢，正在自动继续生成课程骨架（${attempt}/2）` }
              renderJobPanel()
            },
          })
        } catch (error) {
          if (signal.aborted) return
          if (bpController.signal.aborted) {
            state.job = { ...(state.job || {}), status: 'canceled', label: '已取消生成，草稿已保留', error: '已停止生成' }
            renderJobPanel()
            return
          }
          throw error
        }
        if (current?.job) state.job = { ...(state.job || {}), ...current.job, preview: current.job.preview || state.job?.preview }
        if (current?.ok === false) {
          renderJobPanel()
          showToast(current.error || '课程骨架没有生成成功，草稿已保留')
          await refreshAll()
          return
        }
        if (current?.course) state.course = current.course
        updateExpandingCourse(current, { keepRunning: true })
        const expanded = await expandSystemCourse(course.id, 0)
        await refreshAll()
        if (state.course) {
          state.courseTab = 'outline'
          state.courseProposal = null
          renderCourseDetail()
          switchView('course')
        }
        if (expanded?.canceled) showToast('已停止生成，已完成的单元已保存，可以随时继续。')
        else if (expanded?.ok === false) showToast(expanded.error || '课程骨架已保存，可稍后继续展开。')
        else showToast('课程蓝图已生成，请看大纲后确认开课。')
        return
      }
      if (current.course?.id) {
        state.course = current.course
        state.courseTab = 'outline'
        state.courseProposal = null
        if (state.job) { state.job.status = 'completed'; state.job.label = '课程蓝图已生成'; renderJobPanel() }
        await refreshAll()
        await openCourse(current.course.id)
        showToast(`已生成 ${current.course.totalLessons || 0} 讲的课程蓝图，确认后开课。`)
      }
    } catch (error) {
      if (signal.aborted) return
      if (controller.signal.aborted) {
        state.job = { ...(state.job || {}), status: 'canceled', label: '已取消生成，进度已保留', error: '已停止生成' }
        renderJobPanel()
        return
      }
      state.job = { ...(state.job || {}), status: 'failed', label: '制作课程遇到问题', error: error.message }
      renderJobPanel()
      showToast(`制作课程失败：${error.message}`)
      await refreshAll()
    } finally {
      if (state.jobAbort === controller) state.jobAbort = null
      if (button?.isConnected) button.disabled = false
    }
  }

  async function submitClassroomRequest() {
    const input = $('#classroom-question')
    const prompt = input?.value.trim() || ''
    if (state.asideBusy) return
    if (state.requestKind === 'correction' && !prompt) return showToast('写下你认为需要核对的地方')
    if (state.requestKind === 'question' && !prompt) return showToast('先写下你的问题')
    const session = state.session
    const lessonId = session?.lesson?.id || session?.session?.lessonId || ''
    if (!lessonId) return showToast('先打开一门课')
    const current = session.currentStep || {}
    const anchorStepId = current.aside?.anchorStepId || session.session?.currentStepId || current.id || ''
    if (!anchorStepId) return showToast('还没有可提问的步骤')
    const kind = state.requestKind === 'correction' ? 'challenge' : state.requestKind
    const style = kind === 'reexplain' ? (state.reexplainStyle || 'analogy') : ''
    state.asideBusy = true
    const button = $('#send-classroom-request')
    if (button) { button.disabled = true; button.textContent = '老师正在写旁支…' }
    try {
      const result = await runDurableJob('teacher.lesson_aside', {
        lessonId, anchorStepId, kind, prompt,
        style,
      }, { doneLabel: '旁支讲解已追加' })
      if (signal.aborted || !result) return
      if (result?.ok === false) throw new Error(result.error || '老师暂时没能生成旁支')
      if (input) input.value = ''
      if (result?.aside) {
        const aside = result.aside
        state.asidePreviewId = aside.id || ''
        const existing = Array.isArray(session.asides) ? session.asides : []
        session.asides = existing.some((item) => item.id === aside.id) ? existing : [...existing, aside]
        session.asidePreview = aside
      }
      renderBoard()
      await refreshAll()
      if (state.asidePreviewId && state.session) {
        const matched = (state.session.asides || []).find((item) => item.id === state.asidePreviewId)
        if (matched) state.session.asidePreview = matched
        renderBoard()
      }
      showToast('老师已经在白板当前步骤后追加了旁支讲解。')
    } catch (error) {
      showToast(`旁支生成失败：${error.message}`)
    } finally {
      state.asideBusy = false
      if (button?.isConnected) { button.disabled = false; button.textContent = '交给老师' }
    }
  }

  function showHelp() {
    if ($('#tour-cover')) return
    const cover = node('div', 'tour-cover')
    cover.id = 'tour-cover'
    cover.addEventListener('click', (event) => { if (event.target === cover) cover.remove() })
    const card = node('div', 'tour-card')
    card.appendChild(node('h2', '', '课堂导览'))
    card.appendChild(node('p', '', '先听老师把当前这句讲完，再点上一页或下一页查看讲解记录。随堂题答错或不理解，可以直接回到白板重讲。'))
    ;[
      ['1', '边讲边写', '按播放听讲解，白板会逐步写上关键词、公式、图表示意或表格；也可以点步进自己控制速度。'],
      ['2', '随手提问', '右侧「举手提问」「换个讲法」「这一步不对？」会保留在当前讲次，把问题交给老师。'],
      ['3', '随堂检查', '每 4–6 步有一道检查题。先选信心再提交，解析可能要求你写出推理过程或简答。'],
      ['4', '错题回练', '答错后可以在练习页的错题本点「去白板讲这题」或下次到期复习，掌握度会随证据更新。'],
      ['5', '按需备课', '课程蓝图只确定路线。第一次打开一讲才准备板书内容，其他讲次不会占用生成时间。'],
    ].forEach(([number, title, detail]) => {
      const step = node('div', 'tour-step')
      step.appendChild(node('span', '', number))
      const copy = node('div'); copy.appendChild(node('strong', '', title)); copy.appendChild(node('p', '', detail)); step.appendChild(copy)
      card.appendChild(step)
    })
    const actions = node('div', 'tour-actions')
    const close = node('button', 'btn primary', '知道了，继续学习'); close.type = 'button'; close.addEventListener('click', () => cover.remove()); actions.appendChild(close)
    card.appendChild(actions); cover.appendChild(card); document.body.appendChild(cover)
    close.focus?.()
    card.addEventListener('keydown', (event) => { if (event.key === 'Escape') cover.remove() })
  }


  function applyDisplayPrefs() {
    const rootEl = root.querySelector('.plugin-root') || root
    rootEl.classList.toggle('theme-light', resolvedBoardTheme() === 'light')
    rootEl.classList.toggle('theme-dark', resolvedBoardTheme() !== 'light')
    rootEl.dataset.textSize = state.textSize || 'normal'
    rootEl.dataset.boardFont = state.boardFont || 'hand'
    rootEl.dataset.boardView = state.boardView || 'canvas'
    const voice = $('#class-voice')
    if (voice) { const silent = state.muted || state.voiceEngine === 'off'; voice.textContent = silent ? '🔇 声音关' : '🔊 声音开'; voice.setAttribute('aria-pressed', String(!silent)); voice.classList.toggle('active', !silent) }
    const captions = $('#class-captions')
    if (captions) { captions.classList.toggle('active', state.captionsVisible); captions.setAttribute('aria-pressed', String(state.captionsVisible)) }
    const cap = $('#caption-bar')
    if (cap) cap.hidden = !state.captionsVisible
  }

  function closeClassMenus() {
    const menu = $('#reexplain-menu')
    if (menu) menu.hidden = true
    const trigger = $('#class-reexplain')
    if (trigger) trigger.setAttribute('aria-expanded', 'false')
  }

  async function persistSettings(patch) {
    try {
      const result = await call('teacher.settings_update', patch)
      if (result?.ok) state.settingsRemote = result.settings
      try {
        localStorage.setItem('teacher.boardTheme', state.boardTheme)
        localStorage.setItem('teacher.textSize', state.textSize)
        localStorage.setItem('teacher.voiceAuto', state.voiceAuto ? 'on' : 'off')
        localStorage.setItem('teacher.boardFont', state.boardFont)
        localStorage.setItem('teacher.boardView', state.boardView)
      } catch { /* optional preference storage */ }
    } catch (error) {
      showToast(`设置已应用到本页，但保存失败：${error.message}`)
    }
  }



  async function openProject(courseId, projectId) {
    const result = await call('teacher.project_get', { courseId, projectId })
    if (signal.aborted) return
    state.projectDetail = result
    switchView('project')
  }

  function renderProject() {
    const main = $('#project-detail-main'); if (!main) return
    const detail = state.projectDetail
    clear(main)
    if (!detail?.project) { main.appendChild(node('p', 'empty-inline', '从课程详情 → 项目 中打开一个实战项目。')); return }
    const project = detail.project
    $('#project-title').textContent = project.title
    $('#project-meta').textContent = `${detail.courseTitle || ''}${project.unitTitle ? ' · ' + project.unitTitle : ''} · ${project.kind || '项目'}`
    const brief = node('section', 'panel')
    brief.appendChild(node('h3', '', '项目说明'))
    const briefBody = node('div', 'project-brief-text'); appendRich(briefBody, project.brief || '暂无详细说明。'); brief.appendChild(briefBody)
    if (project.skills?.length) {
      const skills = node('div', 'skills'); project.skills.forEach((skill) => skills.appendChild(node('span', '', skill))); brief.appendChild(skills)
    }
    main.appendChild(brief)
    if (project.milestones?.length) {
      const ms = node('section', 'panel')
      ms.appendChild(node('h3', '', '里程碑'))
      const ol = document.createElement('ol'); ol.className = 'project-milestones'
      project.milestones.forEach((item) => {
        const li = document.createElement('li')
        const strong = node('strong', '', item.title || '')
        li.appendChild(strong)
        if (item.detail) { const d = node('div', 'project-milestone-detail'); appendRich(d, item.detail); li.appendChild(d) }
        ol.appendChild(li)
      })
      ms.appendChild(ol); main.appendChild(ms)
    }
    if (project.rubric?.length) {
      const rb = node('section', 'panel')
      rb.appendChild(node('h3', '', '评分标准'))
      project.rubric.forEach((item) => {
        const row = node('div', 'project-rubric-row')
        const copy = node('div'); copy.appendChild(node('strong', '', item.criterion || '')); if (item.detail) copy.appendChild(node('span', 'muted tiny', ` · ${item.detail}`))
        row.append(copy, node('span', 'status-badge', `${item.points ?? 0} 分`)); rb.appendChild(row)
      })
      main.appendChild(rb)
    }
    if (project.starterFiles?.length) {
      const files = node('section', 'panel')
      files.appendChild(node('h3', '', '起始文件'))
      const list = node('div', 'concept-pills'); project.starterFiles.forEach((file) => list.appendChild(node('span', 'concept-pill', file)))
      files.appendChild(list); main.appendChild(files)
    }
    const submissions = detail.submissions || []
    const subPanel = node('section', 'panel')
    subPanel.appendChild(node('h3', '', `提交记录 · ${submissions.length}`))
    if (!submissions.length) subPanel.appendChild(node('p', 'muted tiny', '还没有提交记录。在右侧写下说明并提交。'))
    submissions.forEach((sub) => {
      const card = node('div', 'project-submission')
      const head = node('div', 'project-submission-head')
      head.append(node('strong', '', sub.review?.total ?? 0 + ' / ' + (sub.review?.max ?? 100) + ' 分'), node('small', 'muted tiny', new Date(sub.createdAt).toLocaleString()))
      card.appendChild(head)
      const notes = node('p', 'project-submission-notes'); appendRich(notes, sub.notes || ''); card.appendChild(notes)
      if (sub.review?.summary) card.appendChild(node('p', 'muted small', sub.review.summary))
      ;(sub.review?.scores || []).forEach((score) => {
        const row = node('div', 'project-score-row')
        row.append(node('span', '', `${score.criterion} · ${score.comment || ''}`), node('span', 'status-badge', `${score.points}/${score.max}`))
        card.appendChild(row)
      })
      if (sub.review?.nextSteps?.length) {
        const ul = document.createElement('ul'); sub.review.nextSteps.forEach((item) => { const li = document.createElement('li'); appendRich(li, item); ul.appendChild(li) })
        card.appendChild(ul)
      }
      subPanel.appendChild(card)
    })
    main.appendChild(subPanel)
  }

  function renderAbout() {
    const version = state.dashboard?.status?.version || '0.5.0'
    const schema = state.dashboard?.status?.databaseSchema || 7
    const v = $('#about-version'); if (v) v.textContent = version
    const st = $('#about-storage'); if (st) st.textContent = `本机 SQLite · schema ${schema}`
  }

  function stopPaperTimer() {
    if (state.paperTimer) { clearInterval(state.paperTimer); state.paperTimer = null }
  }

  function paperRemainingSeconds(run) {
    if (!run?.paper) return 0
    const limit = (run.paper.requestedMinutes || 45) * 60
    const started = Date.parse(run.paper.startedAt || '') || Date.now()
    const elapsed = Math.max(0, Math.floor((Date.now() - started) / 1000))
    if (run.paper.finished) {
      const finishedAt = Date.parse(run.paper.finishedAt || '') || Date.now()
      const used = Math.max(0, Math.floor((finishedAt - started) / 1000))
      return Math.max(0, limit - used)
    }
    return Math.max(0, limit - elapsed)
  }

  function updatePaperTimer() {
    const el = $('#paper-timer')
    if (!el || !state.paperRun) return
    const left = paperRemainingSeconds(state.paperRun)
    const m = Math.floor(left / 60), s = left % 60
    el.textContent = `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
    el.classList.toggle('low', left <= 300)
    el.classList.toggle('over', left <= 0 && !state.paperRun.paper?.finished)
    if (left <= 0 && !state.paperRun.paper?.finished) {
      stopPaperTimer()
      submitPaper(true)
    }
  }

  function startPaperTimer() {
    stopPaperTimer()
    updatePaperTimer()
    if (state.paperRun && !state.paperRun.paper?.finished) {
      state.paperTimer = setInterval(updatePaperTimer, 1000)
    }
  }

  async function openExam(exam) {
    state.exam = exam || null
    switchView('exam')
    if (!state.exam?.id) return
    try {
      const result = await call('teacher.plan_get', { days: 14 })
      if (signal.aborted) return
      const exams = result.exams || []
      state.exam = exams.find((e) => e.id === state.exam.id) || state.exam
      state.planMeta = result
      renderExam()
    } catch (error) { if (!signal.aborted) showToast(error.message) }
  }

  function renderExam() {
    if (!$('#view-exam')) return
    const exam = state.exam || (state.planMeta?.exams || [])[0] || null
    state.exam = exam
    const title = $('#exam-title'), meta = $('#exam-meta'), notes = $('#exam-notes'), stateLabel = $('#exam-notes-state')
    if (!exam) {
      if (title) title.textContent = '还没有考试'
      if (meta) meta.textContent = '先在“学习计划”里添加一个考试日期，再回来准备模拟卷。'
      if (notes) { notes.value = ''; notes.disabled = true }
      if (stateLabel) stateLabel.textContent = '等待添加考试'
      $('#paper-list')?.replaceChildren(node('p', 'empty-inline', '添加考试后可以在这里生成限时模拟卷。'))
      return
    }
    const course = (state.courses || []).find((c) => c.id === exam.courseId)
    if (title) title.textContent = exam.title
    if (meta) meta.textContent = `${exam.day} · ${course?.title || (exam.courseId ? exam.courseId : '不限课程')} · 从课程蓝图生成限时模拟卷，交卷后逐题解析。`
    if (notes) notes.disabled = false
    if (notes && document.activeElement !== notes) notes.value = (state.planMeta?.settings?.examNotes || {})[exam.id] || ''
    if (stateLabel) stateLabel.textContent = (state.planMeta?.settings?.examNotes || {})[exam.id] ? '已保存' : '保存在本机'
    renderPaperList()
    if (!state.examLoading) {
      state.examLoading = true
      Promise.all([call('teacher.plan_get', { days: 14 }).catch(() => null), loadPapers().catch(() => null)]).then(([planResult]) => {
        state.examLoading = false
        if (signal.aborted || !planResult) return
        state.planMeta = planResult
        if (state.view === 'exam') renderExam()
      })
    }
  }

  function renderPaperList() {
    const list = $('#paper-list'); if (!list) return
    const examId = state.exam?.id || ''
    const papers = (state.papers || []).filter((p) => !examId || p.examId === examId)
    const count = $('#exam-paper-count'); if (count) count.textContent = `${papers.length} 份`
    clear(list)
    if (!papers.length) {
      list.appendChild(node('p', 'empty-inline', '还没有模拟卷。点击“生成一份模拟卷”，老师会按课程大纲限时出题。'))
      return
    }
    papers.forEach((paper) => {
      const row = node('div', 'paper-row')
      const copy = node('div', 'paper-row-copy')
      copy.append(node('strong', '', paper.title), node('span', '', `${paper.items?.length || 0} 题 · ${paper.totalPoints || 100} 分 · 限时 ${paper.requestedMinutes} 分钟`))
      const status = paper.finished ? `已交卷 · ${paper.earnedPoints ?? 0}/${paper.totalPoints ?? 100} 分` : (paper.answered ? `作答中 · ${paper.answered}/${paper.items?.length || 0}` : '未开始')
      copy.appendChild(node('small', '', status))
      const actions = node('div', 'toolbar')
      const open = node('button', 'btn small primary', paper.finished ? '查看解析' : (paper.answered ? '继续作答' : '开始作答'))
      open.type = 'button'
      open.addEventListener('click', () => withBusy(open, async () => {
        const res = paper.finished ? await call('teacher.paper_get', { paperId: paper.id }) : await call('teacher.paper_start', { paperId: paper.id })
        if (signal.aborted) return
        state.paperRun = res
        state.paper = res.paper
        state.paperResults = res.results || null
        state.paperAnswers = res.answers || {}
        state.paperReveal = Boolean(res.finished)
        switchView('paper')
        startPaperTimer()
      }))
      const del = node('button', 'btn small ghost', '删除'); del.type = 'button'
      del.addEventListener('click', () => withBusy(del, async () => {
        const res = await call('teacher.paper_delete', { paperId: paper.id })
        if (res?.ok) { state.papers = state.papers.filter((p) => p.id !== paper.id); renderPaperList() }
      }))
      actions.append(open, del)
      row.append(copy, actions); list.appendChild(row)
    })
  }

  function renderPaper() {
    const run = state.paperRun
    const body = $('#paper-body'), footer = $('#paper-footer')
    if (!body || !footer) return
    clear(body); clear(footer)
    if (!run?.paper) {
      body.appendChild(node('p', 'empty-inline', '回到备考页选择一份模拟卷。'))
      return
    }
    const paper = run.paper
    const reveal = Boolean(run.finished || state.paperReveal)
    $('#paper-title').textContent = paper.title
    $('#paper-meta').textContent = `${paper.courseTitle || '课程模拟卷'} · ${paper.items.length} 题 · 满分 ${paper.totalPoints} 分 · 限时 ${paper.requestedMinutes} 分钟`
    const answers = state.paperAnswers || {}
    const results = state.paperResults || []
    const answered = Object.keys(answers).filter((k) => answers[k] !== undefined && answers[k] !== '').length
    $('#paper-progress-fill').style.width = `${paper.items.length ? Math.round(answered / paper.items.length * 100) : 0}%`
    if (reveal) {
      const score = paper.earnedPoints ?? 0
      const summary = node('section', 'paper-score-card')
      summary.innerHTML = ''
      const scoreStrong = node('strong', '', `${score} / ${paper.totalPoints || 100}`)
      const sub = node('span', '', `${paper.finished ? '已完成 · ' : ''}已作答 ${answered}/${paper.items.length} 题${paper.needsReview ? ` · ${paper.needsReview} 题待老师复核` : ''}`)
      const retry = node('button', 'btn small ghost', '再做一次'); retry.type = 'button'
      retry.addEventListener('click', () => withBusy(retry, async () => { const res = await runDurableJob('teacher.paper_create', { examId: paper.examId || undefined, courseId: paper.courseId, count: paper.items.length, minutes: paper.requestedMinutes }, { doneLabel: '模拟卷已生成' }); if (res?.ok) { state.paperRun = null; state.paperReveal = false; switchView('exam'); await loadPapers() } }))
      summary.append(scoreStrong, sub, retry)
      body.appendChild(summary)
    }
    paper.items.forEach((item, index) => {
      const result = results.find((r) => r.id === item.id)
      const card = node('section', `paper-question${reveal && result ? (result.needsReview ? ' review' : result.correct ? ' correct' : ' wrong') : ''}`)
      const head = node('div', 'paper-q-head')
      head.append(node('span', 'paper-q-no', `第 ${index + 1} 题`), node('span', 'paper-q-meta', `${item.kind === 'choice' ? '选择题' : item.kind === 'number' ? '计算题' : item.kind === 'blank' ? '填空题' : item.kind === 'work' ? '过程题' : '简答题'} · ${item.points} 分`))
      card.appendChild(head)
      const prompt = node('div', 'paper-q-prompt'); appendRich(prompt, item.prompt); card.appendChild(prompt)
      const saved = answers[item.id]
      if (item.kind === 'choice') {
        const opts = node('div', 'paper-options')
        ;(item.options || []).forEach((opt, optIndex) => {
          const btn = node('button', `paper-option${saved === optIndex ? ' selected' : ''}${reveal && result ? (optIndex === result.correctAnswer ? ' is-correct' : (saved === optIndex && !result.correct ? ' is-wrong' : '')) : ''}`)
          btn.type = 'button'; btn.disabled = reveal
          btn.append(node('span', 'paper-option-key', String.fromCharCode(65 + optIndex)))
          const label = node('span', 'paper-option-label'); appendRich(label, opt); btn.appendChild(label)
          btn.addEventListener('click', () => savePaperAnswer(item.id, optIndex))
          opts.appendChild(btn)
        })
        card.appendChild(opts)
      } else {
        const input = node(reveal ? 'div' : 'textarea', `paper-answer-box${reveal ? ' paper-answer-read' : ''}`)
        if (reveal) { const answerText = saved !== undefined ? String(saved) : '（未作答）'; appendRich(input, answerText) }
        else { input.value = saved !== undefined ? String(saved) : ''; input.rows = item.kind === 'work' || item.kind === 'short' ? 4 : 1; input.placeholder = '写下你的答案…'; input.addEventListener('input', () => { state.paperAnswers = { ...state.paperAnswers, [item.id]: input.value } }); input.addEventListener('blur', () => savePaperAnswer(item.id, input.value, true)) }
        card.appendChild(input)
      }
      if (reveal && result) {
        const feedback = node('div', `paper-feedback ${result.needsReview ? 'review' : result.correct ? 'correct' : 'wrong'}`)
        if (result.needsReview) feedback.appendChild(node('strong', '', '待老师复核'))
        else feedback.appendChild(node('strong', '', result.correct ? `回答正确 · +${result.earned} 分` : '回答有误'))
        if (result.correctAnswer !== undefined && !result.correct) {
          const ca = node('div', 'paper-correct-answer'); ca.append(node('span', '', '参考答案：'))
          const val = Array.isArray(result.correctAnswer) ? result.correctAnswer.join(' / ') : (item.kind === 'choice' && typeof result.correctAnswer === 'number' ? `${String.fromCharCode(65 + result.correctAnswer)}. ${(item.options || [])[result.correctAnswer] ?? ''}` : String(result.correctAnswer))
          const txt = node('span', ''); appendRich(txt, val); ca.appendChild(txt); feedback.appendChild(ca)
        }
        if (result.rubric?.length) {
          const rub = node('ul', 'paper-rubric'); result.rubric.forEach((line) => { const li = document.createElement('li'); appendRich(li, line); rub.appendChild(li) })
          feedback.append(node('span', 'paper-rubric-title', '评分要点'), rub)
        }
        if (result.explanation) { const ex = node('div', 'paper-explanation'); appendRich(ex, result.explanation); feedback.appendChild(ex) }
        card.appendChild(feedback)
      }
      body.appendChild(card)
    })
    if (!reveal) {
      const submit = node('button', 'btn primary', '交卷')
      submit.type = 'button'
      submit.addEventListener('click', () => withBusy(submit, () => submitPaper(false)))
      footer.append(node('span', 'muted tiny', `已作答 ${answered}/${paper.items.length} 题`), submit)
    } else {
      const back = node('button', 'btn ghost', '← 返回备考'); back.type = 'button'; back.addEventListener('click', () => switchView('exam'))
      footer.append(node('span', 'muted tiny', '解析与成绩已保存'), back)
    }
  }

  async function savePaperAnswer(itemId, answer, quiet = false) {
    if (!state.paperRun?.paper) return
    state.paperAnswers = { ...state.paperAnswers, [itemId]: answer }
    try {
      const res = await call('teacher.paper_answer', { paperId: state.paperRun.paper.id, itemId, answer })
      if (!quiet && res?.ok && state.paperRun?.paper && !state.paperReveal) renderPaper()
    } catch (error) { if (!quiet) showToast(error.message) }
  }

  async function submitPaper(auto = false) {
    if (!state.paperRun?.paper) return
    const paperId = state.paperRun.paper.id
    stopPaperTimer()
    const promises = Object.entries(state.paperAnswers || {}).map(([itemId, answer]) => call('teacher.paper_answer', { paperId, itemId, answer }).catch(() => null))
    await Promise.all(promises)
    const res = await call('teacher.paper_finish', { paperId })
    if (signal.aborted) return
    state.paperRun = res
    state.paper = res.paper
    state.paperResults = res.results || []
    state.paperAnswers = res.answers || {}
    state.paperReveal = true
    renderPaper()
    if (auto) showToast('时间到，已自动交卷。')
    loadPapers()
  }

  async function loadPapers() {
    try {
      const res = await call('teacher.paper_list', {})
      if (signal.aborted) return
      state.papers = res.papers || []
      renderPaperList()
    } catch { /* ignore */ }
  }

  function renderSettings() {
    const theme = $('#setting-theme')
    if (theme) theme.querySelectorAll('[data-board-theme]').forEach((button) => button.classList.toggle('active', button.dataset.boardTheme === state.boardTheme))
    const textSize = $('#setting-text')
    if (textSize) textSize.querySelectorAll('[data-text-size]').forEach((button) => button.classList.toggle('active', button.dataset.textSize === state.textSize))
    const font = $('#setting-board-font')
    if (font) font.querySelectorAll('[data-board-font]').forEach((button) => button.classList.toggle('active', button.dataset.boardFont === state.boardFont))
    const view = $('#setting-board-view')
    if (view) view.querySelectorAll('[data-board-view]').forEach((button) => button.classList.toggle('active', button.dataset.boardView === state.boardView))
    const engine = $('#setting-voice-engine')
    if (engine) engine.querySelectorAll('[data-voice-engine]').forEach((button) => button.classList.toggle('active', (button.dataset.voiceEngine || 'browser') === state.voiceEngine))
    const rate = $('#setting-voice-rate')
    if (rate) rate.value = String(state.voiceRate || 1)
    const rateValue = $('#setting-voice-rate-value')
    if (rateValue) rateValue.textContent = `${Number(state.voiceRate || 1).toFixed(1)}×`
    const autoPlay = $('#setting-autoplay')
    if (autoPlay) { autoPlay.classList.toggle('active', state.autoPlay); autoPlay.textContent = state.autoPlay ? '开启' : '关闭' }
    const captions = $('#setting-captions')
    if (captions) { captions.classList.toggle('active', state.captionsVisible); captions.textContent = state.captionsVisible ? '开启' : '关闭' }
    const version = $('#setting-version')
    if (version) version.textContent = state.dashboard?.status?.version || '0.5.0'
    const storage = $('#setting-storage')
    if (storage) storage.textContent = `SQLite · schema ${state.dashboard?.status?.databaseSchema || 9}`
  }

  function renderBoardSteps(container, steps, options = {}) {
    clear(container)
    if (!steps || !steps.length) {
      container.appendChild(node('div', 'aha-empty', options.empty || '还没有可播放的板书。'))
      return
    }
    const index = Math.max(0, Math.min(steps.length - 1, options.index || 0))
    const step = steps[index]
    const ops = stepOperations(step)
    const visible = Number.isFinite(options.opIndex) ? Math.max(1, Math.min(ops.length, options.opIndex)) : ops.length
    const classShell = node('div', 'aha-class compact-aha-class')
    const classBar = node('div', 'aha-classBar')
    const crumb = node('div', 'aha-col'); crumb.style.gap = '0'
    crumb.append(node('span', 'aha-crumb', options.crumb || ''), node('span', 'aha-cardTitle', options.title || ''))
    classBar.appendChild(crumb)
    classShell.appendChild(classBar)
    const classMain = node('div', 'aha-classMain')
    const boardHost = node('section', 'aha-stage aha-board compact-board board-shell')
    boardHost.dataset.theme = resolvedBoardTheme()
    boardHost.dataset.font = state.boardFont === 'standard' ? 'standard' : 'hand'
    boardHost.dataset.view = state.boardView === 'pages' ? 'pages' : 'canvas'
    const pageSteps = steps.slice(0, index + 1).map((item, stepIndex) => stepIndex === index ? { ...item, ops: ops.slice(0, visible) } : item)
    const layout = layoutBoardOps(pageSteps)
    let activePage = 0
    ops.slice(0, visible).forEach((raw, opIndex) => {
      const hit = layout.where.get(raw.id || `s${index}-o${opIndex}`)
      if (hit) activePage = Math.max(activePage, hit.page)
    })
    const boardRoot = state.boardView === 'pages'
      ? node('div', 'aha-boardScroll')
      : node('div', 'aha-canvasWorld')
    const compactPagerKey = `${options.scope || 'compact'}:${index}:${visible}`
    if (state.lastCompactBoardKey !== compactPagerKey || state.lastCompactBoardActivePage !== activePage) {
      state.lastCompactBoardKey = compactPagerKey
      state.lastCompactBoardActivePage = activePage
      state.compactBoardPage = activePage
    }
    const compactShownPage = Math.max(0, Math.min(Math.max(0, layout.pages.length - 1), state.compactBoardPage))
    if (state.boardView === 'pages' && layout.pages.length > 1) {
      const pager = node('div', 'aha-pager compact-pager')
      for (let p = 0; p <= Math.max(activePage, compactShownPage); p += 1) {
        const button = node('button', '', String(p + 1))
        button.type = 'button'
        button.dataset.active = String(p === compactShownPage)
        button.setAttribute('aria-label', `第 ${p + 1} 页`)
        button.addEventListener('click', () => { state.compactBoardPage = p; options.onPage?.(p) || renderAssistOrShortsForPager(container) })
        pager.appendChild(button)
      }
      boardHost.appendChild(pager)
    }
    const pages = state.boardView === 'pages' ? [layout.pages[compactShownPage]].filter(Boolean) : layout.pages.filter((_, p) => p <= activePage)
    const marks = new Map()
    pageSteps.forEach((entryStep, stepIndex) => (entryStep.ops || []).forEach((raw, opIndex) => {
      const op = normalizeBoardOp(raw)
      if (op.t === 'mark' && op.ref) marks.set(op.ref, [...(marks.get(op.ref) || []), { id: op.id || `s${stepIndex}-o${opIndex}`, style: op.style || 'underline' }])
    }))
    pages.forEach((pageData) => {
      const frame = node('section', state.boardView === 'pages' ? 'aha-boardPage' : 'aha-frame')
      if (pageData.title) { const h = node('h2', 'aha-boardTitle'); const sp = node('span'); appendRich(sp, pageData.title); h.appendChild(sp); frame.appendChild(h) }
      const cols = node('div', 'aha-cols')
      pageData.columns.forEach((colEntries, columnIndex) => {
        const col = node('div', 'aha-colBody'); col.dataset.col = String(columnIndex)
        colEntries.forEach((entry) => {
          if (entry.stepIndex === index && entry.opIndex >= visible) return
          col.appendChild(renderOp(entry.op, entry.stepIndex === index && entry.opIndex === visible - 1, marks.get(entry.id) || [], false))
        })
        cols.appendChild(col)
      })
      frame.appendChild(cols)
      boardRoot.appendChild(frame)
    })
    boardHost.appendChild(boardRoot)
    renderBoardCameraButtons(boardHost)
    installBoardCamera(boardHost)
    boardHost.__cameraApply?.()
    classMain.appendChild(boardHost)
    classShell.appendChild(classMain)
    if (step.say) { const compactCaption = node('p', 'aha-caption compact-board-caption'); appendRich(compactCaption, step.say); classShell.appendChild(compactCaption) }
    const controls = node('div', 'aha-controls board-controls compact-controls')
    const prev = node('button', 'aha-btn ghost', '⏮'); prev.type = 'button'; prev.disabled = index <= 0; prev.title = '上一步'; prev.addEventListener('click', () => options.onStep?.(index - 1))
    const play = node('button', 'aha-btn primary', options.playing ? '⏸ 暂停' : '▶ 播放'); play.type = 'button'; play.addEventListener('click', () => options.onPlay?.(index))
    const next = node('button', 'aha-btn ghost', '⏭'); next.type = 'button'; next.disabled = index >= steps.length - 1; next.title = '下一步'; next.addEventListener('click', () => options.onStep?.(index + 1))
    const print = node('span', 'aha-tag stepprint', `第 ${index + 1} / ${steps.length} 步`)
    controls.append(prev, play, next, print)
    classShell.appendChild(controls)
    container.appendChild(classShell)
  }

  function renderAssistOrShortsForPager(container) {
    if (container?.closest?.('#view-assist')) renderAssist()
    else if (container?.closest?.('#view-shorts')) renderShorts()
    else if (container?.closest?.('.assist-layout')) renderAssist()
  }

  function stopCompactPlayback() {
    if (state.assistTimer) clearInterval(state.assistTimer)
    state.assistTimer = null
    state.assistPlaying = false
    state.shortsTimer = null
    state.shortsPlaying = false
  }

  function startCompactPlayback(scope, steps, startIndex, rerender) {
    const key = scope === 'assist' ? 'assist' : 'shorts'
    if (state[`${key}Timer`]) { clearInterval(state[`${key}Timer`]); state[`${key}Timer`] = null; state[`${key}Playing`] = false; rerender(); return }
    const step = steps[startIndex]
    if (!step) return
    state[`${key}Playing`] = true
    state[`${key}OpIndex`] = 0
    const ops = stepOperations(step)
    rerender()
    const interval = Math.max(450, Math.min(1800, ((step.say?.length || 40) * 55) / Math.max(1, ops.length)))
    state[`${key}Timer`] = setInterval(() => {
      state[`${key}OpIndex`] += 1
      if (state[`${key}OpIndex`] > ops.length) {
        clearInterval(state[`${key}Timer`]); state[`${key}Timer`] = null
        state[`${key}Playing`] = false
        state[`${key}OpIndex`] = Number.POSITIVE_INFINITY
      }
      if (state.view !== (scope === 'assist' ? 'assist' : 'shorts')) stopCompactPlayback()
      else rerender()
    }, interval)
  }

  function renderAssist() {
    const modes = $('#assist-modes')
    if (modes) modes.querySelectorAll('.mode').forEach((button) => { const on = button.dataset.assistMode === state.assistMode; button.classList.toggle('active', on); button.setAttribute('data-active', String(on)) })
    const note = $('#assist-mode-note')
    if (note) note.textContent = { explain: '讲个概念 · 老师会用白板逐步板书', solve: '陪我解题 · 写出关键步骤和验证', visualize: '画出来看看 · 用图示建立直觉' }[state.assistMode] || '即时答疑'
    const host = $('#assist-classroom-host')
    if (host) {
      clear(host)
      const current = state.assistItem
      if (current) {
        const card = node('section', 'aha-class compact-aha-class')
        renderBoardSteps(card, state.assistSteps, { compact: true, crumb: '即时答疑', title: current.title || '老师讲解', index: state.assistItemIndex, opIndex: state.assistOpIndex, playing: state.assistPlaying,
          onStep: (idx) => { state.assistItemIndex = Math.max(0, Math.min(state.assistSteps.length - 1, idx)); state.assistOpIndex = Number.POSITIVE_INFINITY; renderAssist() },
          onPlay: (idx) => startCompactPlayback('assist', state.assistSteps, idx, renderAssist) })
        const close = node('button', 'aha-btn ghost small', '关闭板书'); close.type = 'button'; close.addEventListener('click', () => { stopCompactPlayback(); state.assistItem = null; state.assistSteps = []; renderAssist() })
        card.querySelector('.aha-classBar')?.appendChild(close)
        host.appendChild(card)
        const pageTitle = $('#view-assist .page-heading')
        if (pageTitle) pageTitle.hidden = true
      } else {
        const pageTitle = $('#view-assist .page-heading')
        if (pageTitle) pageTitle.hidden = false
      }
    }
    const lede = $('#assist-mode-note')
    const history = $('#assist-history-list')
    if (history) {
      clear(history)
      const items = state.studioItems.filter((item) => item.kind === 'assist')
      if (!items.length) history.appendChild(node('div', 'aha-empty', '还没有答疑记录。输入问题后，老师的白板讲解会保存在这里。'))
      items.forEach((item) => {
        const button = node('button', `history-question aha-option${state.assistItem?.id === item.id ? ' active' : ''}`)
        button.type = 'button'
        button.append(node('b', '', item.title || '老师讲解'), node('small', '', new Date(item.updatedAt || item.createdAt || Date.now()).toLocaleString()))
        button.addEventListener('click', () => withBusy(button, () => openAssistItem(item.id)))
        history.appendChild(button)
      })
    }
    const send = $('#assist-send')
    if (send) send.disabled = state.assistBusy
  }

  async function openAssistItem(itemId) {
    const result = await call('teacher.studio_get', { itemId })
    if (signal.aborted) return
    const item = result.item
    let content = item?.content || {}
    if (typeof content === 'string') { try { content = JSON.parse(content) } catch { content = {} } }
    state.assistItem = item
    state.assistThreadId = item.sourceQuery || ''
    state.assistSteps = Array.isArray(content.steps) ? content.steps : []
    state.assistItemIndex = 0
    state.assistOpIndex = Number.POSITIVE_INFINITY
    state.assistPlaying = false
    stopCompactPlayback(); renderAssist()
  }

  async function submitAssist() {
    const input = $('#assist-input')
    const text = input?.value.trim() || ''
    if (!text || state.assistBusy) return
    state.assistBusy = true
    stopCompactPlayback()
    renderAssist()
    try {
      const result = await runDurableJob('teacher.assist_generate', { mode: state.assistMode, request: text, threadId: state.assistThreadId || '', materialIds: state.assistMaterialIds || [] }, { doneLabel: '板书答疑已生成' })
      if (signal.aborted || !result) return
      if (result?.ok === false) throw new Error(result.error || '老师暂时没能回答')
      const item = result.item || null
      if (item) {
        state.studioItems = [item, ...state.studioItems.filter((x) => x.id !== item.id)]
        let content = item.content || {}
        if (typeof content === 'string') { try { content = JSON.parse(content) } catch { content = {} } }
        state.assistThreadId = result.threadId || item.sourceQuery || ''
        state.assistItem = item
        state.assistSteps = Array.isArray(content.steps) ? content.steps : (result.steps || [])
        state.assistItemIndex = 0
        state.assistOpIndex = Number.POSITIVE_INFINITY
        input.value = ''
        showToast('老师已生成板书讲解，按播放可以逐步板书。')
      } else {
        showToast('老师没有返回可播放的板书，请重试。')
      }
    } catch (error) {
      showToast(`提问失败：${error.message}`)
    } finally {
      state.assistBusy = false
      if (state.view === 'assist') renderAssist()
    }
  }

  function highlightMatches(text, query) {
    const value = String(text || '')
    const container = document.createDocumentFragment()
    const words = [...new Set(String(query || '').split(/\s+/).filter(Boolean))].sort((a, b) => b.length - a.length)
    if (!words.length) { container.appendChild(document.createTextNode(value)); return container }
    const escaped = words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    const pattern = new RegExp(`(${escaped.join('|')})`, 'gi')
    let last = 0
    for (const match of value.matchAll(pattern)) {
      if (match.index > last) container.appendChild(document.createTextNode(value.slice(last, match.index)))
      const mark = document.createElement('mark')
      mark.textContent = match[0]
      container.appendChild(mark)
      last = match.index + match[0].length
    }
    if (last < value.length) container.appendChild(document.createTextNode(value.slice(last)))
    return container
  }

  function renderMaterials() {
    const grid = $('#material-list')
    if (!grid) return
    clear(grid)
    document.querySelectorAll('[data-material-filter]').forEach((button) => {
      const on = (button.dataset.materialFilter === (state.materialFilter || 'all'))
      button.classList.toggle('active', on)
      button.setAttribute('data-active', String(on))
    })
    const query = ($('#material-search')?.value || '').trim().toLowerCase()
    const items = [...(state.library || [])]
    for (const course of state.courses || []) {
      for (const material of course.materials || []) {
        if (!items.some((item) => (item.title || item.reference) === (material.title || material.reference))) items.push({ ...material, courseTitle: course.title })
      }
    }
    let shown = items
    if (state.materialFilter === 'digested') shown = shown.filter((item) => item.persisted && item.summary && item.summary !== '')
    if (state.materialFilter === 'course') shown = shown.filter((item) => item.courseId || item.courseTitle)
    if (query && !(state.materialSearchResults && state.materialSearchResults.query === query)) shown = shown.filter((item) => [item.title, item.summary, item.courseTitle, item.reference, item.kind].join(' ').toLowerCase().includes(query))
    const stats = $('#material-stats')
    if (stats) {
      const persisted = items.filter((item) => item.persisted).length
      const digested = state.studioItems.filter((item) => item.kind === 'digest').length
      stats.textContent = `本地保存 ${persisted} 份资料 · ${digested} 份速记` + (shown.length ? ` · 当前显示 ${shown.length} 份` : '')
    }
    const hits = $('#material-hits')
    const found = state.materialSearchResults
    if (hits && found && found.query === query) {
      hits.hidden = false
      clear(hits)
      const head = node('div', 'aha-spread')
      head.appendChild(node('b', '', found.results.length ? `找到 ${found.results.length} 条全文匹配` : `没有匹配「${found.query}」`))
      const close = node('button', 'aha-btn ghost small', '关闭'); close.type = 'button'; close.addEventListener('click', () => { state.materialSearchResults = null; const input = $('#material-search'); if (input) input.value = ''; renderMaterials() }); head.appendChild(close)
      hits.appendChild(head)
      found.results.forEach((hit) => {
        const item = node('button', 'aha-libraryHit')
        item.type = 'button'
        item.appendChild(node('span', 'aha-libraryHitWhere', hit.title || '资料'))
        const snippet = node('span', 'aha-libraryHitText')
        snippet.replaceChildren(highlightMatches(hit.snippet || '', found.query))
        item.appendChild(snippet)
        item.addEventListener('click', () => { state.materialSearchResults = null; document.querySelector(`[data-material="${hit.materialId}"]`)?.scrollIntoView?.({ block: 'center', behavior: 'smooth' }); renderMaterials() })
        hits.appendChild(item)
      })
    } else if (hits) { hits.hidden = true; if (!query) state.materialSearchResults = null }
    if (!shown.length) {
      grid.appendChild(node('div', 'aha-empty', query ? '没有匹配的资料。换个关键词试试。' : '还没有资料。点击「添加资料」上传一份讲义、笔记或教材文本，老师会保存并使用它。'))
      return
    }
    shown.forEach((material) => {
      const row = node('article', 'aha-card material-card')
      row.dataset.material = material.id || ''
      const top = node('div', 'aha-spread')
      top.style.alignItems = 'flex-start'
      const copy = node('div', 'aha-col'); copy.style.gap = '2px'; copy.style.flex = '1'; copy.style.minWidth = 'min(220px,100%)'
      copy.appendChild(node('b', '', material.title || material.reference || '未命名资料'))
      const metaText = [material.kind ? material.kind.toUpperCase() : 'SOURCE', material.pages ? `${material.pages} 页` : '', material.persisted ? '已保存' : '', material.courseTitle || (material.courseId ? `课程 ${clip(material.courseId, 12)}` : '')].filter(Boolean).join(' · ')
      copy.appendChild(node('span', 'aha-hint', metaText))
      top.appendChild(copy)
      const buttons = node('div', 'aha-row'); buttons.style.gap = '6px'
      if (material.persisted) {
        const remove = node('button', 'aha-btn ghost small', '删除'); remove.type = 'button'; remove.addEventListener('click', () => withBusy(remove, () => removeMaterial(material)))
        buttons.appendChild(remove)
      }
      top.appendChild(buttons)
      row.appendChild(top)
      if (material.summary) row.appendChild(node('p', 'aha-hint', material.summary))
      if (material.reference) row.appendChild(node('span', 'aha-hint', clip(material.reference, 100)))
      if (material.persisted) {
        const actions = node('div', 'aha-row'); actions.style.gap = '6px'
        const digest = node('button', 'aha-btn small primary', '消化成速记'); digest.type = 'button'; digest.addEventListener('click', () => withBusy(digest, () => digestMaterial(material)))
        actions.appendChild(digest)
        ;[['sheet','速查表'],['cards','闪卡'],['notes','笔记'],['quiz','测验']].forEach(([kind,label], index) => {
          const tool = node('button', 'aha-btn small', label); tool.type = 'button'; tool.addEventListener('click', () => withBusy(tool, () => generateFromMaterial(material, kind))); actions.appendChild(tool)
        })
        row.appendChild(actions)
      }
      grid.appendChild(row)
    })
  }

  async function removeMaterial(material) {
    if (!material?.id) return
    await call('teacher.material_delete', { materialId: material.id })
    if (signal.aborted) return
    state.library = state.library.filter((item) => item.id !== material.id)
    await refreshAll()
    showToast('资料已删除。')
  }

  async function digestMaterial(material) {
    const result = await runDurableJob('teacher.material_digest', { materialId: material.id }, { doneLabel: '资料速记已生成' })
    if (signal.aborted || !result) return
    if (result?.ok === false) return showToast(result.error || '速记生成失败')
    if (result?.item) state.studioItems = [result.item, ...state.studioItems.filter((item) => item.id !== result.item.id)]
    await refreshAll()
    state.studioKind = 'digest'; state.studioItem = result.item
    switchView('studio')
    showToast('资料已消化，速记已保存到学习工具。')
  }

  async function generateFromMaterial(material, kind) {
    const result = await runDurableJob('teacher.studio_generate', { kind, materialIds: [material.id], focus: $('#studio-focus')?.value.trim() || '' }, { doneLabel: '学习材料已生成' })
    if (signal.aborted || !result) return
    if (result?.ok === false) return showToast(result.error || '生成失败')
    if (result?.item) state.studioItems = [result.item, ...state.studioItems.filter((item) => item.id !== result.item.id)]
    await refreshAll()
    state.studioKind = kind; state.studioItem = result.item
    switchView('studio')
    showToast('已生成并保存到学习工具。')
  }

  async function uploadMaterialFiles(files) {
    const rawFiles = Array.from(files || []).slice(0, 10)
    if (!rawFiles.length) return
    let added = 0
    for (const file of rawFiles) {
      let content = ''
      if (file.size <= 250000 && (/^text\//.test(file.type) || /\.(txt|md|markdown|csv|json|html|htm|xml|tex)$/i.test(file.name))) {
        try { content = (await file.text()).slice(0, 200000) } catch { content = '' }
      }
      if (!content.trim()) {
        showToast(`「${file.name}」没有可读取的文本内容，已跳过。请上传文本文件。`)
        continue
      }
      const response = await call('teacher.material_upload', { title: file.name, kind: /\.pdf$/i.test(file.name) ? 'pdf' : 'source', content, source: file.name })
      if (response?.ok) added += 1
    }
    if (added) { await refreshAll(); showToast(`已保存 ${added} 份资料到本地资料库。`) }
  }

  function renderStudio() {
    const select = $('#studio-course')
    if (select) {
      const ready = (state.courses || []).filter((course) => course.status === 'ready')
      const selected = state.studioCourseId || ''
      clear(select)
      const only = document.createElement('option'); only.value = ''; only.textContent = '仅用资料库'; select.appendChild(only)
      ready.forEach((course) => { const opt = document.createElement('option'); opt.value = course.id; opt.textContent = course.title; opt.selected = course.id === selected; select.appendChild(opt) })
    }
    const picked = $('#studio-picked')
    if (picked) {
      const persisted = (state.library || []).filter((item) => item.persisted)
      const course = (state.courses || []).find((entry) => entry.id === state.studioCourseId)
      picked.textContent = course ? `当前来源：${course.title} · 点击下方任一工具，老师会生成并保存为课程材料。` : (persisted.length ? `已选资料：${persisted.map((item) => item.title).join('、')}` : '还没有可用资料。先在资料库添加一份文本资料，或选择一门已确认课程。')
    }
    const result = $('#studio-result')
    if (!result) return
    clear(result)
    const all = state.studioItems || []
    const kindLabel = { sheet: '速查表', notes: '笔记', cards: '闪卡', quiz: '测验', digest: '速记' }
    const section = (title, kinds) => {
      const items = all.filter((item) => kinds.includes(item.kind))
      const wrap = node('section', 'aha-col')
      wrap.appendChild(node('h3', 'aha-cardTitle', title))
      if (!items.length) { wrap.appendChild(node('div', 'aha-empty', '还没有生成记录')); return wrap }
      const grid = node('div', 'aha-grid')
      items.forEach((item) => {
        const card = node('article', 'aha-card')
        card.dataset.click = 'true'
        card.appendChild(node('span', 'aha-tag', kindLabel[item.kind] || item.kind || '材料'))
        const titleB = node('b', '', item.title || '学习材料'); card.appendChild(titleB)
        const foot = node('div', 'aha-spread aha-cardFoot')
        foot.appendChild(node('span', 'aha-hint', new Date(item.updatedAt || item.createdAt || Date.now()).toLocaleDateString()))
        const actions = node('span', 'aha-row'); actions.style.gap = '6px'
        const open = node('button', 'aha-btn small', '打开'); open.type = 'button'; open.addEventListener('click', (event) => { event.stopPropagation(); state.studioItem = item; state.studioKind = item.kind; renderStudio() })
        const del = node('button', 'aha-btn ghost small', '删除'); del.type = 'button'; del.addEventListener('click', (event) => { event.stopPropagation(); withBusy(del, async () => { await call('teacher.studio_delete', { itemId: item.id }); state.studioItems = state.studioItems.filter((x) => x.id !== item.id); if (state.studioItem?.id === item.id) state.studioItem = null; renderStudio() }) })
        actions.append(open, del); foot.appendChild(actions); card.appendChild(foot)
        card.addEventListener('click', () => { state.studioItem = item; state.studioKind = item.kind; renderStudio() })
        grid.appendChild(card)
      })
      wrap.appendChild(grid)
      return wrap
    }
    if (state.studioItem) {
      const item = state.studioItem
      let content = item.content || {}
      if (typeof content === 'string') { try { content = JSON.parse(content) } catch { content = {} } }
      const detail = node('section', 'aha-card studio-detail')
      const head = node('div', 'aha-spread')
      const copy = node('div'); copy.append(node('span', 'aha-tag', { sheet: '速查表', notes: '学习笔记', quiz: '测验', cards: '闪卡', digest: '长文档速记' }[item.kind] || '学习材料'), node('h3', '', item.title || '学习材料'))
      head.appendChild(copy)
      const close = node('button', 'aha-btn ghost small', '收起'); close.type = 'button'; close.addEventListener('click', () => { state.studioItem = null; renderStudio() })
      head.appendChild(close); detail.appendChild(head)
      renderStudioContent(detail, item, content)
      result.appendChild(detail)
    }
    result.appendChild(section('速查表 · 笔记', ['sheet', 'notes']))
    result.appendChild(section('闪卡 · 测验', ['cards', 'quiz', 'digest']))
  }

  function renderStudioContent(container, item, content) {
    if (content.overview) container.appendChild(node('p', 'studio-overview', content.overview))
    if (content.summary) container.appendChild(node('p', 'studio-overview', content.summary))
    if (Array.isArray(content.keyPoints) && content.keyPoints.length) {
      const list = node('ul', 'studio-points'); content.keyPoints.forEach((point) => { const li = document.createElement('li'); appendRich(li, point); list.appendChild(li) }); container.appendChild(list)
    }
    if (Array.isArray(content.sections)) {
      content.sections.forEach((section) => {
        const block = node('div', 'studio-section'); block.appendChild(node('h4', '', section.heading || section.title || '要点'))
        if (section.content) { const p = document.createElement('p'); appendRich(p, section.content); block.appendChild(p) }
        if (Array.isArray(section.items) && section.items.length) { const ul = document.createElement('ul'); section.items.forEach((point) => { const li = document.createElement('li'); appendRich(li, point); ul.appendChild(li) }); block.appendChild(ul) }
        container.appendChild(block)
      })
    }
    if (Array.isArray(content.structure)) {
      content.structure.forEach((section) => {
        const block = node('div', 'studio-section'); block.appendChild(node('h4', '', section.heading || '要点'))
        if (Array.isArray(section.points)) { const ul = document.createElement('ul'); section.points.forEach((point) => { const li = document.createElement('li'); appendRich(li, point); ul.appendChild(li) }); block.appendChild(ul) }
        container.appendChild(block)
      })
    }
    if (Array.isArray(content.questions) && content.questions.length) {
      const block = node('div', 'studio-section'); block.appendChild(node('h4', '', '继续追问'))
      const ul = document.createElement('ul'); content.questions.forEach((q) => { const li = document.createElement('li'); appendRich(li, q); ul.appendChild(li) }); block.appendChild(ul); container.appendChild(block)
    }
    if (Array.isArray(content.cards)) {
      const cards = node('div', 'studio-cards-grid')
      content.cards.forEach((card) => { const tile = node('div', 'studio-card-tile'); const q = node('strong'); appendRich(q, card.front); const a = node('p'); appendRich(a, card.back); tile.append(q, a); cards.appendChild(tile) })
      container.appendChild(cards)
    }
    if (Array.isArray(content.items)) {
      content.items.forEach((entry, idx) => {
        const block = node('div', 'studio-question')
        const prompt = node('p'); prompt.append(node('strong', '', `${idx + 1}. `)); appendRich(prompt, entry.prompt || ''); block.appendChild(prompt)
        if (Array.isArray(entry.options)) { const opts = node('ol'); entry.options.forEach((opt) => { const li = document.createElement('li'); appendRich(li, opt); opts.appendChild(li) }); block.appendChild(opts) }
        if (entry.explanation) { const ex = document.createElement('p'); ex.className = 'muted tiny'; appendRich(ex, `解析：${entry.explanation}`); block.appendChild(ex) }
        container.appendChild(block)
      })
    }
  }

  async function runStudioTool(kind) {
    if (state.studioBusy) return
    state.studioBusy = true
    try {
      const focus = $('#studio-focus')?.value.trim() || ''
      const courseId = state.studioCourseId || ''
      let result
      if (courseId) {
        const course = (state.courses || []).find((c) => c.id === courseId)
        const unit = (course?.units || [])[0]
        if (!unit) return showToast('这门课还没有单元')
        result = await runDurableJob('teacher.studio_generate', { kind, courseId, unitId: unit.id, focus }, { doneLabel: '学习材料已生成' })
        if (!result) return
        if (result?.ok === false) return showToast(result.error || '生成失败')
        await refreshAll()
        if (kind === 'sheet' || kind === 'cards' || kind === 'quiz') {
          if (kind === 'sheet') { state.course = course; state.courseTab = 'sheets'; await openCourse(course.id); state.courseTab = 'sheets'; renderCourseDetail(); switchView('course') }
          else if (kind === 'cards') { state.course = course; await openCourse(course.id); state.courseTab = 'practice'; renderCourseDetail(); switchView('course') }
          else { state.course = course; await openCourse(course.id); state.courseTab = 'practice'; renderCourseDetail(); switchView('course') }
          showToast('课程学习材料已生成并保存。')
          return
        }
      } else {
        const materials = (state.library || []).filter((item) => item.persisted).slice(0, 4)
        const materialIds = materials.map((item) => item.id)
        if (!materialIds.length) { switchView('library'); return showToast('先添加一份资料，或选择一门已确认课程。') }
        result = await runDurableJob('teacher.studio_generate', { kind, materialIds, focus }, { doneLabel: '学习材料已生成' })
        if (!result) return
        if (result?.ok === false) return showToast(result.error || '生成失败')
      }
      if (result?.item) {
        state.studioItems = [result.item, ...state.studioItems.filter((item) => item.id !== result.item.id)]
        state.studioKind = kind
        state.studioItem = result.item
        await refreshAll()
        renderStudio()
        showToast('学习材料已生成并保存。')
      }
    } catch (error) { showToast(error.message) } finally {
      state.studioBusy = false
    }
  }

  function renderShorts() {
    const stage = $('#shorts-stage')
    if (!stage) return
    clear(stage)
    const current = state.shortsCurrent || state.shortsItems[0] || null
    if (state.shortsBusy) {
      stage.appendChild(node('div', 'aha-empty', '老师正在为你准备两分钟白板短片…'))
    } else if (!current) {
      stage.appendChild(node('div', 'aha-empty', '输入一个主题，老师会生成可播放的白板短片。'))
    } else {
      let content = current.content || {}
      if (typeof content === 'string') { try { content = JSON.parse(content) } catch { content = {} } }
      const steps = Array.isArray(content.steps) ? content.steps : []
      state.shortsCurrent = current
      state.shortsSteps = steps
      if (state.shortsItemIndex >= steps.length) state.shortsItemIndex = 0
      renderBoardSteps(stage, steps, { compact: false, crumb: '讲解短片', title: current.title || '两分钟白板短片', index: state.shortsItemIndex, opIndex: state.shortsOpIndex, playing: state.shortsPlaying,
        onStep: (idx) => { state.shortsItemIndex = Math.max(0, Math.min(steps.length - 1, idx)); state.shortsOpIndex = Number.POSITIVE_INFINITY; renderShorts() },
        onPlay: (idx) => startCompactPlayback('shorts', steps, idx, renderShorts) })
    }
    const history = $('#shorts-history-list')
    if (history) {
      clear(history)
      if (!state.shortsItems.length) history.appendChild(node('div', 'aha-empty', '还没有短片。生成一段后会保存在这里。'))
      state.shortsItems.forEach((item) => {
        const row = node('div', 'aha-row'); row.style.flexWrap = 'nowrap'; row.style.alignItems = 'flex-start'
        const open = node('button', `aha-option${state.shortsCurrent?.id === item.id ? ' active' : ''}`); open.type = 'button'; open.style.cssText = 'flex:1;min-width:0'
        open.append(node('b', '', clip(item.title, 44)), node('small', '', new Date(item.createdAt || item.updatedAt || Date.now()).toLocaleString()))
        open.addEventListener('click', () => withBusy(open, async () => {
          state.shortsCurrent = item; state.shortsSteps = []; state.shortsItemIndex = 0; state.shortsOpIndex = Number.POSITIVE_INFINITY; stopCompactPlayback(); renderShorts()
        }))
        const del = node('button', 'aha-btn ghost small', '删除'); del.type = 'button'
        del.addEventListener('click', () => withBusy(del, async () => { await call('teacher.studio_delete', { itemId: item.id }); state.shortsItems = state.shortsItems.filter((x) => x.id !== item.id); if (state.shortsCurrent?.id === item.id) state.shortsCurrent = null; renderShorts() }))
        row.append(open, del); history.appendChild(row)
      })
    }
  }

  async function makeShort() {
    const input = $('#shorts-topic'); const topic = input?.value.trim() || ''
    const url = $('#shorts-url')?.value.trim() || ''
    if ((!topic && !url) || state.shortsBusy) return
    state.shortsBusy = true
    stopCompactPlayback()
    renderShorts()
    try {
      const response = await runDurableJob('teacher.short_generate', { topic, url }, { doneLabel: '讲解短片已生成' })
      if (signal.aborted || !response) return
      if (response?.ok === false) throw new Error(response.error || '短片生成失败')
      if (response?.item) {
        state.shortsItems = [response.item, ...state.shortsItems.filter((item) => item.id !== response.item.id)]
        state.shortsCurrent = response.item
        state.shortsItemIndex = 0; state.shortsOpIndex = Number.POSITIVE_INFINITY
        if (input) input.value = ''
        if ($('#shorts-url')) $('#shorts-url').value = ''
        showToast('两分钟白板短片已生成并保存。')
      }
    } catch (error) { showToast(error.message) } finally {
      state.shortsBusy = false
      if (state.view === 'shorts') renderShorts()
    }
  }

  function speakCurrentStep() {
    if (!state.session?.currentStep) return
    if (state.muted) state.muted = false
    if (state.voiceEngine === 'off') { state.voiceEngine = 'browser'; persistSettings({ voiceEngine: 'browser' }) }
    applyDisplayPrefs()
    const text = state.session.currentStep.say || state.session.currentStep.title || ''
    if (!text) return
    if ('speechSynthesis' in globalThis && 'SpeechSynthesisUtterance' in globalThis) {
      try {
        speechSynthesis.cancel()
        const utterance = new SpeechSynthesisUtterance(text)
        utterance.lang = state.session.lesson?.language || 'zh-CN'
        utterance.rate = Number($('#speed')?.value) || state.voiceRate || 1
        speechSynthesis.speak(utterance)
      } catch { showToast('本地语音暂时不可用。') }
    }
  }

  function bindEvents() {
    $all('[data-view]').forEach((button) => {
      button.addEventListener('click', () => switchView(button.dataset.view))
    })
    const homeGoal = $('#home-goal')
    if (homeGoal) {
      if (state.homeDraft && !homeGoal.value) homeGoal.value = state.homeDraft
      const syncHomeDraft = () => saveHomeDraft(homeGoal.value)
      homeGoal.addEventListener('input', syncHomeDraft)
      homeGoal.addEventListener('compositionend', syncHomeDraft)
      homeGoal.addEventListener('change', syncHomeDraft)
    }
    $('.composer')?.addEventListener('click', (event) => {
      if (event.target?.closest?.('button, input, textarea, select, a, label')) return
      homeGoal?.focus()
    })
    // DSH-style classroom controls
    $('#class-voice')?.addEventListener('click', () => {
      state.muted = !state.muted
      if (state.muted) { try { speechSynthesis.cancel() } catch { /* optional voice */ } }
      state.voiceEngine = state.muted ? 'off' : 'browser'
      persistSettings({ voiceEngine: state.voiceEngine })
      applyDisplayPrefs()
    })
    $('#class-captions')?.addEventListener('click', () => {
      state.captionsVisible = !state.captionsVisible
      applyDisplayPrefs()
    })
    $('#class-hand')?.addEventListener('click', () => {
      stopPlayback()
      const input = $('#classroom-question')
      if (input) { input.focus(); input.scrollIntoView?.({ behavior: 'smooth', block: 'center' }) }
      state.requestKind = 'question'
      $all('[data-request-kind]').forEach((item) => item.classList.toggle('active', item.dataset.requestKind === 'question'))
      if ($('#request-kind-label')) $('#request-kind-label').textContent = requestKindLabel('question')
    })
    $('#class-reexplain')?.addEventListener('click', () => {
      const menu = $('#reexplain-menu')
      if (!menu) return
      menu.hidden = !menu.hidden
      $('#class-reexplain')?.setAttribute('aria-expanded', String(!menu.hidden))
    })
    $all('[data-reexplain-style]').forEach((button) => {
      button.addEventListener('click', () => {
        state.requestKind = 'reexplain'
        state.reexplainStyle = button.dataset.reexplainStyle || 'analogy'
        closeClassMenus()
        const input = $('#classroom-question')
        if (input) { input.value = ''; input.placeholder = `请用「${button.textContent}」的方式重新讲当前这一步。`; input.focus() }
        $all('[data-request-kind]').forEach((item) => item.classList.toggle('active', item.dataset.requestKind === 'reexplain'))
        if ($('#request-kind-label')) $('#request-kind-label').textContent = '换个讲法'
      })
    })
    $('#class-challenge')?.addEventListener('click', () => {
      stopPlayback()
      state.requestKind = 'correction'
      const input = $('#classroom-question')
      if (input) { input.value = ''; input.placeholder = '你觉得这一步哪里可能不对？写下你的理由'; input.focus(); input.scrollIntoView?.({ behavior: 'smooth', block: 'center' }) }
      $all('[data-request-kind]').forEach((item) => item.classList.toggle('active', item.dataset.requestKind === 'correction'))
      if ($('#request-kind-label')) $('#request-kind-label').textContent = '这一步不对？'
    })
    // Home mode buttons: clicking a non-course mode pre-fills the input context.
    $all('#home-modes .mode').forEach((button) => {
      button.addEventListener('click', () => {
        state.mode = button.dataset.mode
        $all('#home-modes .mode').forEach((item) => item.classList.toggle('active', item === button))
        const input = $('#home-goal')
        if (input) {
          input.placeholder = { course: '比如：三周内搞懂线性代数里的特征值 ｜ 把这份讲义变成一门课', explain: '比如：为什么特征向量方向不变？', solve: '比如：帮我解这道线性代数题，并检查我的步骤', visualize: '比如：用图画出正交投影是什么样子', digest: '添加一份讲义或长文档，老师会帮你消化成知识结构', short: '比如：两分钟讲懂特征值' }[button.dataset.mode] || '写下你想学的内容'
        }
      })
    })
    // Instant Q&A
    $all('#assist-modes [data-assist-mode]').forEach((button) => {
      button.addEventListener('click', () => { state.assistMode = button.dataset.assistMode || 'explain'; renderAssist() })
    })
    $('#assist-send')?.addEventListener('click', () => withBusy($('#assist-send'), submitAssist))
    $('#assist-input')?.addEventListener('keydown', (event) => { if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) withBusy($('#assist-send'), submitAssist) })
    $('#assist-new')?.addEventListener('click', () => { state.assistThread = []; renderAssist() })
    // Materials
    $('#material-search')?.addEventListener('input', () => { clearTimeout(state.materialSearchTimer); state.materialSearchTimer = setTimeout(renderMaterials, 120) })
    $('#material-search-form')?.addEventListener('submit', (event) => { event.preventDefault(); withBusy(event.submitter, async () => {
      const query = ($('#material-search')?.value || '').trim()
      if (!query) { state.materialSearchResults = null; renderMaterials(); return }
      const result = await call('teacher.material_search', { query })
      state.materialSearchResults = { query, results: result?.results || [] }
      renderMaterials()
    }) })
    $('#material-add')?.addEventListener('click', () => $('#material-files')?.click())
    $('#material-files')?.addEventListener('change', (event) => withBusy(null, async () => {
      await uploadMaterialFiles(event.currentTarget.files)
      event.currentTarget.value = ''
    }))
    $('#material-url')?.addEventListener('click', () => withBusy($('#material-url'), async () => {
      const url = globalThis.prompt?.('粘贴文章链接（例如 https://…）')
      if (!url || !url.trim()) return
      const response = await call('teacher.material_upload', { title: url.trim().slice(0, 80), kind: 'web', content: `来源链接：${url.trim()}\n请结合链接标题与你在对话中了解的目标来使用这份资料；如需正文，请手动粘贴文本内容。`, source: url.trim() })
      if (response?.ok) { await refreshAll(); showToast('链接已保存到资料库。') }
    }))
    $all('[data-material-filter]').forEach((button) => button.addEventListener('click', () => { state.materialFilter = button.dataset.materialFilter || 'all'; renderMaterials() }))
    // Studio tools
    $all('[data-studio]').forEach((button) => button.addEventListener('click', () => withBusy(button, () => runStudioTool(button.dataset.studio))))
    $('#studio-course')?.addEventListener('change', (event) => { state.studioCourseId = event.currentTarget.value; renderStudio() })
    // Shorts
    $('#shorts-make')?.addEventListener('click', (event) => withBusy(event.currentTarget, makeShort))
    $('#shorts-topic')?.addEventListener('keydown', (event) => { if (event.key === 'Enter') withBusy($('#shorts-make'), makeShort) })
    // Settings
    $all('[data-board-theme]').forEach((button) => button.addEventListener('click', () => { state.boardTheme = button.dataset.boardTheme; applyDisplayPrefs(); renderSettings(); persistSettings({ boardTheme: state.boardTheme }) }))
    $all('[data-text-size]').forEach((button) => button.addEventListener('click', () => { state.textSize = button.dataset.textSize; applyDisplayPrefs(); renderSettings(); persistSettings({ textSize: state.textSize === 'normal' ? 'standard' : state.textSize }) }))
    $all('[data-board-font]').forEach((button) => button.addEventListener('click', () => { state.boardFont = button.dataset.boardFont; applyDisplayPrefs(); renderSettings(); persistSettings({ boardFont: state.boardFont }) }))
    $all('[data-board-view]').forEach((button) => button.addEventListener('click', () => { state.boardView = button.dataset.boardView; applyDisplayPrefs(); renderSettings(); persistSettings({ boardView: state.boardView }) }))
    $all('[data-voice-engine]').forEach((button) => button.addEventListener('click', () => { state.voiceEngine = button.dataset.voiceEngine; state.muted = state.voiceEngine === 'off'; applyDisplayPrefs(); renderSettings(); persistSettings({ voiceEngine: state.voiceEngine }) }))
    $('#setting-voice-rate')?.addEventListener('input', (event) => { state.voiceRate = Number(event.currentTarget.value) || 1; renderSettings() })
    $('#setting-voice-rate')?.addEventListener('change', () => persistSettings({ voiceRate: state.voiceRate }))
    $('#setting-voice-test')?.addEventListener('click', () => {
      const text = '你好，这是一段课堂语音试听。'
      if (!('speechSynthesis' in globalThis)) return showToast('当前环境不支持浏览器语音。')
      try { speechSynthesis.cancel(); const u = new SpeechSynthesisUtterance(text); u.lang = 'zh-CN'; u.rate = state.voiceRate || 1; speechSynthesis.speak(u) } catch { showToast('语音试听失败。') }
    })
    $('#setting-autoplay')?.addEventListener('click', () => { state.autoPlay = !state.autoPlay; renderSettings(); persistSettings({ autoPlay: state.autoPlay }) })
    $('#setting-captions')?.addEventListener('click', () => { state.captionsVisible = !state.captionsVisible; applyDisplayPrefs(); renderSettings(); persistSettings({ captions: state.captionsVisible }) })
    // Plan controls
    $('#plan-save')?.addEventListener('click', (event) => withBusy(event.currentTarget, async () => {
      const weekly = Number($('#plan-weekly')?.value) || 300
      const days = [...document.querySelectorAll('#plan-study-days [data-plan-day].active')].map((b) => Number(b.dataset.planDay))
      const result = await call('teacher.plan_save', { weeklyMinutes: weekly, studyDays: days.length ? days : [1,2,3,4,5,6,0] })
      if (result?.ok) { await refreshAll(); showToast('学习节奏已保存。') }
    }))
    $('#plan-exam-form')?.addEventListener('submit', (event) => { event.preventDefault(); withBusy(event.submitter, async () => {
      const title = $('#plan-exam-title')?.value.trim() || ''; const day = $('#plan-exam-day')?.value || ''; const courseId = $('#plan-exam-course')?.value || ''
      if (!title || !day) return showToast('填写考试名称和日期')
      const result = await call('teacher.plan_add_exam', { title, day, courseId })
      if (result?.ok) { await refreshAll(); if ($('#plan-exam-title')) $('#plan-exam-title').value = ''; showToast('考试已加入学习计划。') }
    }) })
    // Project
    $('#project-back')?.addEventListener('click', () => { if (state.course?.id) switchView('course'); else switchView('courses') })
    $('#project-submit')?.addEventListener('click', (event) => withBusy(event.currentTarget, async () => {
      const detail = state.projectDetail; if (!detail?.project) return
      const notes = $('#project-notes')?.value || ''
      if (!notes.trim()) return showToast('请先写下项目说明或完成情况')
      const result = await call('teacher.project_submit', { courseId: detail.courseId, projectId: detail.project.id, notes })
      if (result?.ok) {
        if ($('#project-notes')) $('#project-notes').value = ''
        await openProject(detail.courseId, detail.project.id)
        showToast('项目提交已保存，等待老师复核。')
      }
    }))
    // About / Exam / Paper
    $('#exam-notes-save')?.addEventListener('click', (event) => withBusy(event.currentTarget, async () => {
      if (!state.exam?.id) return
      const notes = $('#exam-notes')?.value || ''
      const result = await call('teacher.exam_notes', { examId: state.exam.id, notes })
      if (result?.ok) {
        state.planMeta = { ...(state.planMeta || {}), settings: { ...((state.planMeta || {}).settings || {}), examNotes: result.examNotes || {} } }
        const stateLabel = $('#exam-notes-state'); if (stateLabel) stateLabel.textContent = notes.trim() ? '已保存' : '保存在本机'
        showToast('考试要求已保存。')
      }
    }))
    $('#paper-create')?.addEventListener('click', (event) => withBusy(event.currentTarget, async () => {
      if (!state.exam?.id) return showToast('请先在“学习计划”里添加考试')
      const count = Number($('#paper-count')?.value) || 10
      const minutes = Number($('#paper-minutes')?.value) || 45
      const result = await runDurableJob('teacher.paper_create', { examId: state.exam.id, count, minutes }, { doneLabel: '模拟卷已生成' })
      if (result?.ok && result.paper) {
        state.papers = [result.paper, ...(state.papers || [])]
        renderPaperList()
        showToast('模拟卷已生成，可以开始作答。')
      } else if (result && result.ok === false) {
        showToast(result.error || '生成模拟卷失败')
      }
    }))
    $('#paper-back')?.addEventListener('click', () => { stopPaperTimer(); switchView('exam') })
    // Sidebar fold
    $('#sidebar-fold')?.addEventListener('click', () => {
      state.navFolded = !state.navFolded
      try { localStorage.setItem('teacher.navFolded', state.navFolded ? '1' : '0') } catch { /* optional */ }
      root.classList.toggle('nav-folded', state.navFolded)
      const btn = $('#sidebar-fold'); if (btn) { btn.textContent = state.navFolded ? '»' : '«'; btn.setAttribute('aria-label', state.navFolded ? '展开导航' : '折叠导航') }
      const tip = $('#sidebar-tip'); if (tip) tip.hidden = true
    })
    $all('.nav-item').forEach((item) => {
      item.addEventListener('mouseenter', () => {
        if (!root.classList.contains('nav-folded') || state.view === 'classroom') return
        const tip = $('#sidebar-tip'); if (!tip) return
        const label = item.querySelector('span:last-child')?.textContent || ''
        const rect = item.getBoundingClientRect(), outer = root.getBoundingClientRect()
        tip.textContent = label
        tip.style.top = `${rect.top - outer.top + rect.height / 2}px`
        tip.style.left = `${rect.right - outer.left + 8}px`
        tip.hidden = false
      })
      item.addEventListener('mouseleave', () => { const tip = $('#sidebar-tip'); if (tip) tip.hidden = true })
      item.addEventListener('focus', () => {
        if (!root.classList.contains('nav-folded')) return
        const tip = $('#sidebar-tip'); if (!tip) return
        tip.textContent = item.querySelector('span:last-child')?.textContent || ''
        const rect = item.getBoundingClientRect(), outer = root.getBoundingClientRect()
        tip.style.top = `${rect.top - outer.top + rect.height / 2}px`
        tip.style.left = `${rect.right - outer.left + 8}px`
        tip.hidden = false
      })
      item.addEventListener('blur', () => { const tip = $('#sidebar-tip'); if (tip) tip.hidden = true })
    })
    // Close popup menus when clicking outside
    root.addEventListener('click', (event) => {
      if (!event.target.closest?.('.class-menu-anchor')) closeClassMenus()
    })
    $('#refresh').addEventListener('click', (event) => withBusy(event.currentTarget, refreshAll))
    $('#top-export').addEventListener('click', () => withBusy($('#top-export'), () => exportLesson()))
    $('#export-lesson').addEventListener('click', () => withBusy($('#export-lesson'), () => exportLesson()))
    $('#add-materials').addEventListener('click', () => $('#home-files').click())
    $('#research-materials').addEventListener('click', (event) => {
      state.webResearch = !state.webResearch
      event.currentTarget.setAttribute('aria-pressed', String(state.webResearch))
    })
    $('#home-files').addEventListener('change', (event) => withBusy(null, () => readAttachmentFiles(event.currentTarget.files)))
    $all('#home-modes .mode').forEach((button) => {
      button.addEventListener('click', () => {
        state.mode = button.dataset.mode
        $all('#home-modes .mode').forEach((item) => item.classList.toggle('active', item === button))
      })
    })
    $('#home-submit').addEventListener('click', (event) => withBusy(event.currentTarget, () => submitHomeGoal(false)))
    $('#home-skip').addEventListener('click', (event) => withBusy(event.currentTarget, () => submitHomeGoal(true)))
    $('#intake-cancel').addEventListener('click', () => { state.intake = null; renderIntake(); switchView('courses') })
    $('#open-help').addEventListener('click', showHelp)
    $('#course-search').addEventListener('input', renderCourses)
    $all('[data-course-filter]').forEach((button) => button.addEventListener('click', () => { state.courseFilter = button.dataset.courseFilter || 'all'; renderCourses() }))
    $('#course-new')?.addEventListener('click', () => { switchView('home'); $('#home-goal')?.focus() })
    $('#course-import')?.addEventListener('click', () => $('#course-import-file')?.click())
    $('#course-import-file')?.addEventListener('change', (event) => withBusy(null, async () => {
      const file = event.currentTarget.files?.[0]
      if (!file) return
      const note = $('#course-import-note')
      try {
        const text = await file.text()
        const result = await call('teacher.course_import', { json: text })
        if (result?.course?.id) { await refreshAll(); await openCourse(result.course.id); showToast('课程包已导入。') }
        else { if (note) { note.hidden = false; note.textContent = '当前宿主未提供课程包导入接口。' } showToast('导入接口不可用。') }
      } catch (error) { if (note) { note.hidden = false; note.textContent = `导入失败：${error.message}` } }
      event.currentTarget.value = ''
    }))
    $('#review-mistakes').addEventListener('click', (event) => {
      const mistakes = (state.dashboard?.mistakes || []).filter((item) => !item.resolvedAt && isMistakeDue(item))
      const next = mistakes[0]
      if (!next) return
      withBusy(event.currentTarget, () => startFromCheck(next.lessonId, next.checkId))
    })
    $('#plan-refresh')?.addEventListener('click', (event) => withBusy(event.currentTarget, refreshAll))
    $('#profile-form').addEventListener('submit', (event) => {
      event.preventDefault()
      withBusy(event.submitter, saveProfile)
    })
    $('#prev-step').addEventListener('click', (event) => withBusy(event.currentTarget, () => moveSession(-1)))
    $('#next-step').addEventListener('click', (event) => withBusy(event.currentTarget, () => moveSession(1)))
    $('#play-step').addEventListener('click', () => beginPlayback(true))
    $('#replay').addEventListener('click', () => beginPlayback(false))
    $('#open-practice').addEventListener('click', () => switchView('practice'))
    $all('[data-request-kind]').forEach((button) => {
      button.addEventListener('click', () => {
        state.requestKind = button.dataset.requestKind
        $all('[data-request-kind]').forEach((item) => item.classList.toggle('active', item === button))
        $('#request-kind-label').textContent = requestKindLabel(state.requestKind)
        $('#classroom-question').placeholder = state.requestKind === 'correction'
          ? '哪一步可能讲错了？写下你的疑问'
          : state.requestKind === 'reexplain'
            ? '比如：打个比方，或者画图讲'
            : '写下你还没想通的地方'
      })
    })
    $('#send-classroom-request').addEventListener('click', (event) => withBusy(event.currentTarget, submitClassroomRequest))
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
      } else if ((event.key === 'v' || event.key === 'V') && state.view === 'classroom' && state.session?.currentStep) {
        event.preventDefault()
        speakCurrentStep()
      } else if (event.key === 'Escape' && state.playing) {
        event.preventDefault()
        stopPlayback()
        state.revealedOps = Number.POSITIVE_INFINITY
        renderBoard()
      }
    }, { signal })
  }

  root.replaceChildren()
  const panel = document.createElement('div')
  panel.className = 'plugin-root'
  panel.innerHTML = template
  root.appendChild(panel)
  for (const view of chatViews()) {
    if (view.form) view.form.addEventListener('submit', (event) => {
      event.preventDefault()
      sendChatMessage(view.input?.value || '', view.key)
    })
    if (view.input) view.input.addEventListener('input', () => {
      state[view.draftKey] = view.input.value
    })
    if (view.stop) view.stop.addEventListener('click', stopChatMessage)
    if (view.clearButton) view.clearButton.addEventListener('click', () => withBusy(view.clearButton, async () => {
      await call('teacher.chat_clear')
      state.chatMessages = []
      renderChat()
    }))
  }
  bindEvents()
  if (state.navFolded) {
    root.classList.add('nav-folded')
    const foldBtn = $('#sidebar-fold'); if (foldBtn) { foldBtn.textContent = '»'; foldBtn.setAttribute('aria-label', '展开导航') }
  }
  refreshAll().catch((error) => {
    if (signal.aborted) return
    showToast(error.message)
    renderAll()
  })

  window.addEventListener('pagehide', () => {
    state.refreshToken += 1
    stopPlayback()
    clearTimeout(toastTimer)
    toastTimer = null
  }, { once: true })
