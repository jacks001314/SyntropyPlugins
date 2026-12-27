import { template } from './template.js'

const root = document.getElementById('app-root')
const abort = new AbortController()
const signal = abort.signal
window.addEventListener('pagehide', () => abort.abort(), { once: true })

const $ = (selector) => root.querySelector(selector)
const $all = (selector) => root.querySelectorAll(selector)

  const state = {
    view: 'home',
    dashboard: null,
    courses: [],
    practices: [],
    cards: [],
    plan: [],
    library: [],
    profile: null,
    pending: [],
    course: null,
    session: null,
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
  }
  let playbackTimer = null
  let playbackFinishTimer = null
  let toastTimer = null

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

  function clear(element) {
    if (element) element.replaceChildren()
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
      .replace(/\\sqrt\{([^}]*)\}/g, '√($1)')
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
    if (view === 'practice') renderPractice()
    if (view === 'plan') renderPlan()
    if (view === 'library') renderLibrary()
    if (view === 'profile') renderProfile()
    if (view === 'classroom') renderBoard()
    if (view === 'chat') renderChat()
    updateTopbar()
    $('.content')?.scrollTo?.({ top: 0, behavior: 'smooth' })
    globalThis.scrollTo?.({ top: 0, behavior: 'smooth' })
  }

  function updateTopbar() {
    const labels = {
      home: ['学习工作台', '今天想弄懂什么？'],
      courses: ['学习库', '我的课程'],
      course: ['课程蓝图', state.course?.title || '课程'],
      practice: ['主动回忆', '练习与复习'],
      plan: ['节奏', '学习计划'],
      library: ['参考来源', '资料'],
      profile: ['因材施教', '我的画像'],
      classroom: ['正在上课', state.session?.lesson?.title || '课堂'],
      chat: ['插件自有对话', '和老师聊聊'],
    }
    const [eyebrow, title] = labels[state.view] || labels.home
    $('#top-eyebrow').textContent = eyebrow
    $('#top-title').textContent = title
    $('#top-export').hidden = state.view !== 'classroom' || !state.session?.session?.lessonId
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
      if (index === 4) state.plan = Array.isArray(result.value) ? result.value : (result.value.days || [])
      if (index === 5) state.session = result.value.session || null
      if (index === 6) state.chatMessages = result.value.messages || []
    })
    if (state.course) {
      const updatedCourse = state.courses.find((course) => course.id === state.course.id)
      state.course = updatedCourse || null
      if (!state.course && state.view === 'course') switchView('courses')
    }
    renderAll()
    if (failures.length) showToast(failures[0].message)
  }

  function renderAll() {
    renderHome()
    renderCourses()
    if (state.course) renderCourseDetail()
    renderPractice()
    renderPlan()
    renderLibrary()
    renderProfile()
    renderStatus()
    renderBoard()
    renderChat()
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
    $('#sidebar-lessons').textContent = `${stats.lessons || 0} 课`
    $('#stat-due').textContent = String(stats.openMistakes || 0)
    $('#stat-pending').textContent = String(stats.pendingReviews || 0)
    $('#due-card-count').textContent = String(state.cards.length)
    $('#due-mistake-count').textContent = String(stats.openMistakes || 0)
    $('#pending-review-count').textContent = String(stats.pendingReviews || 0)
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
  }

  function renderContinue() {
    const grid = $('#continue-grid')
    clear(grid)
    const items = state.dashboard?.continueLearning?.length ? state.dashboard.continueLearning : state.courses.slice(0, 3)
    if (!items.length) {
      const empty = node('div', 'empty-card')
      empty.appendChild(node('strong', '', '还没有课程'))
      empty.appendChild(node('p', '', '在首页写下学习目标，或让老师在对话中创建第一门课。'))
      const sample = node('button', 'btn primary small', '载入示例课')
      sample.addEventListener('click', () => withBusy(sample, loadSample))
      empty.appendChild(sample)
      grid.appendChild(empty)
      return
    }
    for (const course of items) {
      const card = node('article', 'continue-card')
      const top = node('div', 'continue-top')
      top.appendChild(node('span', 'course-emoji', courseEmoji(course)))
      const copy = node('div', 'continue-copy')
      copy.appendChild(node('h3', '', course.title))
      copy.appendChild(node('p', '', course.nextLessonTitle || course.subtitle || '课程已全部完成'))
      top.appendChild(copy)
      card.appendChild(top)
      const track = node('div', 'progress-track')
      const fill = node('div', 'progress-fill')
      fill.style.width = `${course.progressPercent || 0}%`
      track.appendChild(fill)
      card.appendChild(track)
      const meta = node('div', 'continue-meta')
      meta.append(node('span', '', `${course.completedLessons || 0}/${course.totalLessons || 0} 讲`), node('span', '', `${course.progressPercent || 0}%`))
      card.appendChild(meta)
      const action = node('button', 'btn primary full', course.activeSessionID ? '继续学习' : (course.nextLessonReady ? '开始下一讲' : '进入课程'))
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
        run: () => queueSample('贝叶斯思维：一次阳性，你真的病了吗？'),
      },
    ]
    for (const sample of samples) {
      const card = node('article', 'sample-card')
      const top = node('div', 'sample-card-top')
      top.appendChild(node('span', 'course-emoji large', sample.emoji))
      top.appendChild(node('span', 'status-badge ready', '示例'))
      card.appendChild(top)
      card.appendChild(node('h3', '', sample.title))
      card.appendChild(node('p', '', sample.summary))
      const button = node('button', 'btn small', sample.action)
      button.addEventListener('click', () => withBusy(button, sample.run))
      card.appendChild(button)
      grid.appendChild(card)
    }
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
    const courses = state.courses.filter((course) => {
      if (!search) return true
      return [course.title, course.subtitle, course.summary, course.goal, ...(course.units || []).map((unit) => unit.title)]
        .join(' ').toLowerCase().includes(search)
    })
    if (!courses.length) {
      const empty = node('div', 'empty-card wide')
      empty.appendChild(node('strong', '', search ? '没有找到匹配课程' : '课程库还是空的'))
      empty.appendChild(node('p', '', search ? '换个关键词试试。' : '先在首页保存学习目标，或让老师创建课程蓝图。'))
      grid.appendChild(empty)
      return
    }
    for (const course of courses) {
      const card = node('article', 'course-card')
      const top = node('div', 'course-card-top')
      top.appendChild(node('span', 'course-emoji large', courseEmoji(course)))
      const badge = node('span', `status-badge ${course.status}`, course.status === 'ready' ? '可学习' : course.status === 'draft' ? '蓝图草稿' : '已归档')
      top.appendChild(badge)
      card.appendChild(top)
      card.appendChild(node('h2', '', course.title))
      if (course.subtitle) card.appendChild(node('p', 'course-subtitle', course.subtitle))
      card.appendChild(node('p', 'course-summary', course.summary || course.goal || '结构化的私人课程与黑板课堂。'))
      const track = node('div', 'progress-track')
      const fill = node('div', 'progress-fill')
      fill.style.width = `${course.progressPercent || 0}%`
      track.appendChild(fill)
      card.appendChild(track)
      const meta = node('div', 'course-meta')
      meta.append(
        node('span', '', `${course.completedLessons || 0}/${course.totalLessons || 0} 讲`),
        node('span', '', `${course.totalMinutes || 0} 分钟`),
      )
      if (course.nextLessonTitle) meta.appendChild(node('span', '', `下一讲：${clip(course.nextLessonTitle, 22)}`))
      card.appendChild(meta)
      const actions = node('div', 'card-actions')
      const open = node('button', 'btn small', '查看大纲')
      open.addEventListener('click', () => withBusy(open, () => openCourse(course.id)))
      const next = node('button', 'btn small primary', course.nextLessonReady ? '继续学习' : '准备课程')
      next.disabled = !course.nextLessonId && !course.nextLessonTitle
      next.addEventListener('click', () => withBusy(next, async () => {
        if (course.nextLessonId && course.nextLessonReady) return startLesson(course.nextLessonId)
        if (course.nextLessonTitle) return queueCoursePreparation(course)
        return openCourse(course.id)
      }))
      actions.append(open, next)
      card.appendChild(actions)
      grid.appendChild(card)
    }
  }

  async function openCourse(id) {
    const view = await call('teacher.course_get', { courseId: id })
    if (signal.aborted) return
    state.course = view
    renderCourseDetail()
    switchView('course')
  }

  function renderCourseDetail() {
    const course = state.course
    if (!course) return
    const head = $('#course-detail-head')
    clear(head)
    const back = node('button', 'link-button', '← 我的课程')
    back.addEventListener('click', () => switchView('courses'))
    head.appendChild(back)
    const hero = node('div', 'course-detail-hero')
    hero.appendChild(node('span', 'course-emoji xlarge', courseEmoji(course)))
    const copy = node('div', 'course-detail-copy')
    copy.appendChild(node('p', 'eyebrow accent', course.status === 'ready' ? '课程蓝图' : '蓝图草稿'))
    copy.appendChild(node('h2', '', course.title))
    if (course.summary || course.goal) copy.appendChild(node('p', '', course.summary || course.goal))
    const progress = node('div', 'course-progress-line')
    progress.append(node('span', '', `${course.completedLessons || 0}/${course.totalLessons || 0} 讲`), node('span', '', `${course.progressPercent || 0}%`))
    copy.appendChild(progress)
    hero.appendChild(copy)
    if (course.nextLessonId || course.nextLessonTitle) {
      const action = node('button', 'btn primary', course.nextLessonReady ? '继续学习' : '请老师准备下一讲')
      action.addEventListener('click', () => withBusy(action, async () => {
        if (course.nextLessonReady && course.nextLessonId) return startLesson(course.nextLessonId)
        return queueCoursePreparation(course)
      }))
      hero.appendChild(action)
    }
    head.appendChild(hero)
    renderCourseOutline(course)
    const materials = $('#course-materials')
    clear(materials)
    if (!course.materials?.length) materials.appendChild(node('p', 'muted tiny', '这门课还没有登记资料。可在学习请求中附带文本，或让 Agent 在讲次里写入来源。'))
    for (const material of course.materials || []) materials.appendChild(materialRow(material, course))
    const settings = $('#course-settings')
    clear(settings)
    const settingMap = {
      timeline: { intensive: '冲刺', balanced: '稳步', relaxed: '不设期限' },
      size: { auto: '按目标决定', short: '精简', standard: '标准', full: '完整' },
    }
    settings.append(
      metaRow('节奏', settingMap.timeline[course.settings?.timeline] || course.settings?.timeline || '稳步'),
      metaRow('课程规模', settingMap.size[course.settings?.size] || course.settings?.size || '按目标决定'),
      metaRow('每周时间', `${course.settings?.weeklyMinutes || 120} 分钟`),
      metaRow('学习日', (course.settings?.studyDays || []).map((day) => ['日', '一', '二', '三', '四', '五', '六'][day]).join('、')),
    )
    if (course.settings?.deadline) settings.appendChild(metaRow('截止日期', course.settings.deadline))
  }

  function metaRow(label, value) {
    const row = node('div', 'meta-row')
    row.append(node('span', '', label), node('strong', '', value))
    return row
  }

  function renderCourseOutline(course) {
    const container = $('#course-outline')
    clear(container)
    for (const unit of course.units || []) {
      const unitCard = node('section', 'panel unit-card')
      unitCard.appendChild(node('p', 'eyebrow', `单元 · ${unit.title}`))
      if (unit.summary) unitCard.appendChild(node('p', 'unit-summary', unit.summary))
      for (const lecture of unit.lectures || []) {
        const lectureBlock = node('div', 'lecture-block')
        lectureBlock.appendChild(node('h3', '', lecture.title))
        if (lecture.summary) lectureBlock.appendChild(node('p', 'muted tiny', lecture.summary))
        for (const item of lecture.lessons || []) {
          const row = node('div', `lesson-row ${item.status}`)
          const stateIcon = node('span', 'lesson-state', item.status === 'completed' ? '✓' : item.status === 'learning' ? '▶' : '○')
          const copy = node('div', 'lesson-copy')
          copy.appendChild(node('strong', '', item.title))
          const details = [item.estimatedMinutes ? `${item.estimatedMinutes} 分钟` : '', item.depth ? depthLabel(item.depth) : '', item.kind === 'remedial' ? '巩固课' : ''].filter(Boolean)
          if (details.length) copy.appendChild(node('span', '', details.join(' · ')))
          row.append(stateIcon, copy)
          const action = node('button', 'btn small ghost', item.available ? (item.status === 'learning' ? '继续' : item.status === 'completed' ? '复习' : '开始') : '待备课')
          action.addEventListener('click', () => withBusy(action, async () => {
            if (item.lessonId && item.available) return startLesson(item.lessonId)
            return queueCoursePreparation(course, item)
          }))
          row.appendChild(action)
          lectureBlock.appendChild(row)
        }
        unitCard.appendChild(lectureBlock)
      }
      if (!(unit.lectures || []).length) {
        unitCard.appendChild(node('p', 'empty-inline', '老师正在准备这一单元的大纲。'))
      }
      container.appendChild(unitCard)
    }
  }

  function depthLabel(value) {
    return { intuition: '直观理解', definition: '定义概念', derivation: '推导证明', application: '动手应用', extension: '深入拓展' }[value] || value
  }

  async function queueCoursePreparation(course, item = null) {
    const title = item?.title || course.nextLessonTitle
    if (!title) return showToast('还没有可准备的讲次')
    const request = await call('teacher.request_create', {
      kind: 'intake',
      courseId: course.id,
      lessonId: item?.lessonId || '',
      prompt: `请为课程《${course.title}》准备并创建讲次《${title}》。`,
      payload: { mode: 'lesson', courseId: course.id, outlineLessonId: item?.id || '', title },
    })
    if (signal.aborted) return
    state.pending.unshift(request)
    state.requestFiles.set(request.id, [])
    renderPending()
    try {
      await deliverRequest(request)
      showToast('讲次准备请求已发送到插件对话')
    } catch (error) {
      showToast(`请求已保存，但发送失败：${error.message}`)
    }
    switchView('home')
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
    if (item.kind === 'choice') {
      const grid = node('div', 'choice-grid')
      ;(item.options || []).forEach((option, index) => {
        const choice = node('button', 'choice')
        choice.type = 'button'
        choice.classList.toggle('selected', state.practiceChoice === index)
        choice.append(node('span', 'choice-key', String.fromCharCode(65 + index)), node('span', '', option))
        choice.addEventListener('click', () => {
          state.practiceChoice = index
          grid.querySelectorAll('.choice').forEach((button) => button.classList.toggle('selected', button === choice))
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
      feedback.textContent = state.practiceFeedback
      body.appendChild(feedback)
    }
    card.appendChild(body)
    const actions = node('div', 'runner-actions')
    if (state.practiceFeedback) {
      const next = node('button', 'btn primary', state.practiceIndex + 1 >= set.items.length ? '完成练习' : '下一题')
      next.addEventListener('click', () => {
        state.practiceIndex += 1
        state.practiceChoice = null
        state.practiceConfidence = 'unsure'
        state.practiceHintsShown = 0
        state.practiceFeedback = ''
        renderPracticeRunner()
      })
      actions.appendChild(next)
      if (state.practiceFeedback.startsWith('再做一次') || state.practiceFeedback.startsWith('答案不太对')) {
        const retry = node('button', 'btn', '再试一次')
        retry.addEventListener('click', () => { state.practiceFeedback = ''; renderPracticeRunner() })
        actions.appendChild(retry)
      }
    } else {
      const submit = node('button', 'btn primary', '提交答案')
      submit.addEventListener('click', () => withBusy(submit, () => submitPracticeAnswer(item)))
      actions.appendChild(submit)
    }
    card.appendChild(actions)
  }

  function closePractice() {
    state.practiceSession = null
    $('#practice-runner').hidden = true
  }

  async function submitPracticeAnswer(item) {
    let answer
    if (item.kind === 'choice') {
      if (state.practiceChoice === null) return showToast('先选择一个答案')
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

  function renderPlan() {
    const days = state.plan || []
    const summary = $('#plan-summary')
    clear(summary)
    const total = days.reduce((sum, day) => sum + (day.minutes || 0), 0)
    const lessons = days.reduce((sum, day) => sum + day.items.filter((item) => item.kind === 'lesson').length, 0)
    const reviews = days.reduce((sum, day) => sum + day.items.filter((item) => item.kind !== 'lesson').length, 0)
    summary.append(
      metricTile('未来两周', `${total} 分钟`, '预计学习时间'),
      metricTile('下一批课程', `${lessons} 讲`, '按每周可用时间排入'),
      metricTile('复习任务', `${reviews} 项`, '错题和到期闪卡优先'),
    )
    const container = $('#plan-days')
    clear(container)
    if (!days.length) {
      container.appendChild(node('p', 'empty-inline', '还没有可排程的课程。'))
      return
    }
    for (const day of days) {
      const card = node('section', `plan-day${day.label === '今天' ? ' today' : ''}`)
      const head = node('div', 'plan-day-head')
      head.append(node('strong', '', day.label), node('span', '', `${day.minutes || 0} 分钟`), node('small', '', day.date))
      card.appendChild(head)
      if (!day.items.length) card.appendChild(node('p', 'muted tiny', '留白，或用来补上临时发现的问题。'))
      for (const item of day.items || []) {
        const row = node('div', 'plan-item')
        const marker = node('span', `schedule-marker ${item.kind}`)
        marker.textContent = item.kind === 'review' ? '↻' : item.kind === 'flashcards' ? '▣' : '▶'
        const copy = node('div', 'schedule-copy')
        copy.appendChild(node('strong', '', item.title))
        if (item.courseTitle) copy.appendChild(node('span', '', item.courseTitle))
        const action = node('button', 'btn small ghost', item.kind === 'lesson' ? '打开' : '去复习')
        action.addEventListener('click', () => withBusy(action, async () => {
          if (item.kind === 'lesson' && item.lessonId && item.lessonReady) return startLesson(item.lessonId)
          if (item.kind === 'lesson' && item.courseId) return openCourse(item.courseId)
          return switchView('practice')
        }))
        row.append(marker, copy, node('span', 'schedule-minutes', `${item.minutes || 5} 分钟`), action)
        card.appendChild(row)
      }
      container.appendChild(card)
    }
  }

  function metricTile(label, value, note) {
    const card = node('section', 'metric-card')
    card.append(node('span', '', label), node('strong', '', value), node('small', '', note))
    return card
  }

  function renderLibrary() {
    const list = $('#library-list')
    clear(list)
    if (!state.library.length) {
      list.appendChild(node('div', 'empty-card wide', '还没有登记资料。可在首页附上文本资料交给老师，或让 Agent 在讲次中写入来源。'))
      return
    }
    for (const material of state.library) list.appendChild(materialRow(material, null))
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
    if (!$('#profile-form')) return
    $('#profile-name').value = profile.displayName || ''
    $('#profile-goals').value = (profile.goals || []).join('\n')
    $('#profile-preferences').value = (profile.preferences || []).join('\n')
    $('#profile-strengths').value = (profile.strengths || []).join('\n')
    $('#profile-weaknesses').value = (profile.weaknesses || []).join('\n')
    $('#profile-notes').value = profile.notes || ''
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

  function renderBoard() {
    if (!$('#board-body')) return
    const board = $('#board-body')
    const goals = $('#goal-list')
    clear(board)
    clear(goals)
    const session = state.session
    if (!session) {
      renderEmptyBoard(board)
      $('#next-step').disabled = true
      $('#prev-step').disabled = true
      $('#play-step').disabled = true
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
    $('#board-unit').textContent = lesson.unitTitle || lesson.courseTitle || '个人课堂'
    $('#board-title').textContent = completed ? `${lesson.title} · 完成` : (step?.title || lesson.title)
    $('#classroom-title').textContent = lesson.title || '课堂'
    $('#board-step-chip').textContent = completed ? `${total} / ${total}` : `${Math.min(currentIndex + 1, total)} / ${total}`
    $('#step-print').textContent = completed ? `${total} / ${total}` : `${Math.min(currentIndex + 1, total)} / ${total}`
    $('#caption-bar').textContent = completed ? '这节课的板书已经讲完，可以导出讲义或回看任意一步。' : (step?.say || '老师正在准备板书。')
    $('#progress-fill').style.width = `${completed ? 100 : session.progressPercent || 0}%`
    $('#progress-label').textContent = `${completed ? 100 : session.progressPercent || 0}%`
    $('#progress-detail').textContent = completed ? '已完成' : `第 ${Math.min(currentIndex + 1, total)} 步`
    $('#transcript-count').textContent = `${total} 步`
    $('#next-step').textContent = completed ? '已完成' : currentIndex + 1 >= total ? '完成课堂' : '下一步'
    $('#next-step').disabled = completed || !session.canAdvance
    $('#prev-step').disabled = completed ? total === 0 : currentIndex <= 0
    $('#play-step').disabled = completed || !session.currentStep
    $('#replay').disabled = completed || !session.currentStep
    if (completed) board.appendChild(renderCompletion(session))
    else if (step) {
      if (step.aside) board.appendChild(node('span', 'aside-badge', `${asideLabel(step.aside.kind)} · 延伸讲解`))
      const ops = stepOperations(step)
      const visible = Number.isFinite(state.revealedOps) ? ops.slice(0, state.revealedOps) : ops
      for (const op of visible) board.appendChild(renderOp(op))
      if (!visible.length) {
        const box = node('div', 'board-empty')
        box.appendChild(node('strong', '', state.playing ? '老师正在讲解' : '这一页没有板书'))
        box.appendChild(node('p', '', state.playing ? '本步骤只有讲解文本。' : '按「开讲」播放，或直接进入下一步。'))
        board.appendChild(box)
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

  function renderCheck(session) {
    const slot = $('#check-slot')
    clear(slot)
    if (!session || session.session.state === 'completed') return
    const check = session.currentStep?.check
    if (!check) return
    const attempts = (session.answers || []).filter((answer) => answer.checkId === check.id)
    const latest = attempts[attempts.length - 1]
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
      const feedback = node('div', `check-feedback${latest.correct || latest.needsReview ? '' : ' wrong'}`, latest.feedback || (latest.needsReview ? '已保存，等待老师复核。' : '已记录。'))
      body.appendChild(feedback)
      if (latest.needsReview || latest.correct) {
        slot.appendChild(card)
        return
      }
    }
    if (check.kind === 'choice') {
      const grid = node('div', 'choice-grid')
      ;(check.options || []).forEach((option, index) => {
        const choice = node('button', 'choice')
        choice.type = 'button'
        choice.classList.toggle('selected', state.choice === index)
        choice.append(node('span', 'choice-key', String.fromCharCode(65 + index)), node('span', '', option))
        choice.addEventListener('click', () => {
          state.choice = index
          grid.querySelectorAll('.choice').forEach((item) => item.classList.toggle('selected', item === choice))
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
      const hintButton = node('btn', 'btn small ghost', state.hintsShown ? `再看一条提示（${state.hintsShown}/${check.hints.length}）` : '给我一点提示')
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
    actions.appendChild(node('span', 'muted tiny', latest ? '可以修正后再次提交' : '提交后会立即反馈'))
    const submit = node('button', 'btn primary', latest ? '再次提交' : '提交答案')
    submit.type = 'button'
    submit.addEventListener('click', () => withBusy(submit, () => submitAnswer(check)))
    actions.appendChild(submit)
    body.appendChild(actions)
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
      const rule = node('div', 'page-rule')
      wrapper.appendChild(rule)
      if (op.title || op.text) wrapper.appendChild(node('h4', '', op.title || op.text))
      return wrapper
    }
    if (type === 'mark' && op.text) return node('div', 'note-op', op.text)
    return document.createDocumentFragment()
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
    await refreshAll()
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
    if (check.kind === 'choice') {
      if (state.choice === null) return showToast('先选择一个答案')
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
    state.checkKey = ''
    state.choice = null
    state.confidence = 'unsure'
    state.hintsUsed = 0
    state.hintsShown = 0
    renderBoard()
    await refreshAll()
    if (result.answer.needsReview) showToast('答案已保存，等待老师复核。')
    else if (result.answer.correct) showToast('回答正确，可以继续下一步。')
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
      await refreshAll()
    } catch (error) {
      if (/check before advancing/i.test(error.message)) showToast('请先完成当前随堂检查。')
      else if (/changed/i.test(error.message)) {
        showToast('课堂进度已在另一处更新，正在刷新。')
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
    if (!button) return
    button.textContent = state.playing ? '❚❚ 暂停' : '▶ 开讲'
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
          if (state.playing) showToast('本地语音未能播放，板书仍会继续显示。')
        }
        speechSynthesis.speak(utterance)
      } catch {
        showToast('当前环境不支持本地语音，已切换为板书播放。')
      }
    }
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

  async function submitHomeGoal(skipQuestions = false) {
    const goal = $('#home-goal').value.trim()
    if (!goal) {
      $('#home-goal').focus()
      return showToast('先写下你想学的内容')
    }
    const files = [...state.attachmentFiles]
    const request = await call('teacher.request_create', {
      kind: 'intake',
      prompt: goal,
      payload: {
        mode: state.mode,
        goal,
        skipQuestions,
        webResearch: state.webResearch,
        attachments: state.attachments,
      },
    })
    if (signal.aborted) return
    state.pending.unshift(request)
    state.requestFiles.set(request.id, files)
    renderPending()
    const note = $('#handoff-note')
    note.hidden = false
    try {
      await deliverRequest(request, files)
      note.textContent = '学习需求已发给老师。老师会在插件自己的对话里回复。'
      $('#home-goal').value = ''
      state.attachments = []
      state.attachmentFiles = []
      $('#home-files').value = ''
      $('#attachment-note').textContent = '文本资料会随学习需求一起交给老师'
      showToast('学习需求已发送')
    } catch (error) {
      note.textContent = '学习需求已保存，但发送失败。可在下方待处理项里重试。'
      showToast(`需求已保存，但发送失败：${error.message}`)
    }
  }

  async function submitClassroomRequest() {
    const prompt = $('#classroom-question').value.trim()
    if (state.requestKind === 'correction' && !prompt) return showToast('写下你认为需要核对的地方')
    const request = await call('teacher.request_create', {
      kind: state.requestKind,
      sessionId: state.session?.session?.id || '',
      lessonId: state.session?.lesson?.id || '',
      stepId: state.session?.session?.currentStepId || '',
      prompt: prompt || (state.requestKind === 'reexplain' ? '请用另一种方式重新讲当前这一步。' : ''),
      payload: {
        method: state.requestKind,
        stepTitle: state.session?.currentStep?.title || '',
        say: state.session?.currentStep?.say || '',
      },
    })
    if (signal.aborted) return
    state.pending.unshift(request)
    state.requestFiles.set(request.id, [])
    $('#classroom-question').value = ''
    renderPending()
    try {
      await deliverRequest(request)
      showToast('问题已发送')
    } catch (error) {
      showToast(`问题已保存，但发送失败：${error.message}`)
    }
  }

  function bindEvents() {
    $all('[data-view]').forEach((button) => {
      button.addEventListener('click', () => switchView(button.dataset.view))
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
    $('#course-search').addEventListener('input', renderCourses)
    $('#review-mistakes').addEventListener('click', (event) => {
      const mistakes = (state.dashboard?.mistakes || []).filter((item) => !item.resolvedAt && isMistakeDue(item))
      const next = mistakes[0]
      if (!next) return
      withBusy(event.currentTarget, () => startFromCheck(next.lessonId, next.checkId))
    })
    $('#plan-refresh').addEventListener('click', (event) => withBusy(event.currentTarget, refreshAll))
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
  mountSideChat()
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
