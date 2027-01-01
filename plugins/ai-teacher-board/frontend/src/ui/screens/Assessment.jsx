// One assessment: setup (course/upload/generate/manual), timed sitting with
// server-persisted deadline, and the agent-graded report.
import { useEffect, useMemo, useRef, useState } from 'react'

import { base64OfBlob, UPLOAD_CHUNK_BYTES, UPLOAD_MAX_BYTES } from '../api.js'
import { ErrorLine, JobProgress, Spinner } from '../components.jsx'
import { useApp, useJob, useLoad } from '../hooks.js'
import { Icon } from '../icons.jsx'
import { ItemFigure } from '../ItemCard.jsx'
import { RichText } from '../markdown.jsx'
import { loadExamAsset, prepareExamPdf } from '../exam-pdf.js'

function ExamMedia({ api, examId, media }) {
  // Work-directory figures (media.path) are fetched through assessment/asset;
  // only an explicit inline/blob/http url is used directly as an image source.
  const direct = /^(?:data:|blob:|https?:)/iu.test(String(media.url ?? '')) ? media.url : ''
  const [src, setSrc] = useState(direct)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let alive = true
    setFailed(false)
    if (direct) { setSrc(direct); return }
    if (!media.path) { setSrc(''); return }
    setSrc('')
    loadExamAsset(api, examId, media.path)
      .then(url => { if (alive) setSrc(url) })
      .catch(() => { if (alive) setFailed(true) })
    return () => { alive = false }
  }, [api, examId, direct, media.path])
  if (failed) return <span className="aha-assessWarn">原卷图加载失败：{media.alt || media.path}</span>
  if (!src) return <span className="aha-hint" role="status">正在加载原卷图…</span>
  return <figure className="aha-assessFigure">
    <img className="aha-assessMedia" src={src} alt={media.alt || '原卷图形'} />
    {media.caption ? <figcaption className="aha-hint">{media.caption}</figcaption> : null}
  </figure>
}

function ItemMedia({ item, api, examId }) {
  if (!item.media?.length) return null
  return <div className="aha-assessFigures">
    {item.media.map((media, index) => (media.url || media.path)
      ? <ExamMedia key={`${media.path || media.url}-${index}`} api={api} examId={examId} media={media} />
      : null)}
  </div>
}

// The agent reads the PDF's layout transcript, so the authoring request must
// wait until every uploaded PDF has been transcribed in the page.

const ACCEPT = '.pdf,.docx,.doc,.txt,.md,.markdown,.csv,.json,.tex,.py,.js,.ts,.html,.xml,.yaml,.yml,.sql,.c,.cpp,.java,.go,.rs,application/pdf,text/plain,application/vnd.openxmlformats-officedocument.wordprocessingml.document'

function clock(ms) {
  const total = Math.max(0, Math.floor(ms / 1000))
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  const pad = n => String(n).padStart(2, '0')
  return hours > 0 ? `${pad(hours)}:${pad(minutes)}:${pad(seconds)}` : `${pad(minutes)}:${pad(seconds)}`
}

function BackButton({ t, navigate }) {
  return <div className="aha-row"><button type="button" className="aha-btn" data-kind="ghost" onClick={() => navigate('assessments')}>← {t('assessBack')}</button></div>
}

export function AssessmentScreen({ examId }) {
  const { api, t, navigate } = useApp()
  const loaded = useLoad(() => api.call('assessment/get', { examId }), [examId])
  const courses = useLoad(() => api.call('course/list'), [])
  const courseList = Array.isArray(courses.value) ? courses.value : (courses.value?.courses ?? [])
  const grading = useJob()
  const generating = useJob()
  const [error, setError] = useState(null)

  const reload = () => loaded.reload()
  const data = loaded.value
  const exam = data?.exam
  const attempt = data?.attempt

  // Resume an in-flight grading job after a refresh or leaving the page.
  const following = useRef(false)
  useEffect(() => {
    if (attempt?.status !== 'grading' || following.current || grading.running) return
    following.current = true
    grading.run('assessment/submit', { examId: exam?.id ?? examId })
      .then(() => reload())
      .catch(failure => { setError(failure); reload() })
      .finally(() => { following.current = false })
  }, [attempt?.status, exam?.id])

  if (loaded.error && !data) return <div className="aha-page"><BackButton t={t} navigate={navigate} /><ErrorLine error={loaded.error} /></div>
  if (!data) return <div className="aha-page"><BackButton t={t} navigate={navigate} /><Spinner label={t('loading')} /></div>

  if (!attempt?.id) {
    return <div className="aha-page">
      <BackButton t={t} navigate={navigate} />
      <Setup data={data} generating={generating} error={error || generating.error} onReload={reload} onStartError={setError} courseList={courseList} />
    </div>
  }
  if (attempt.status === 'in_progress') {
    return <div className="aha-page">
      <Sitting data={data} t={t} api={api} navigate={navigate} onSubmitted={reload} />
    </div>
  }
  if (attempt.status === 'grading' || grading.running) {
    return <div className="aha-page">
      <BackButton t={t} navigate={navigate} />
      <section className="aha-card">
        <h2 className="aha-title">{exam.title}</h2>
        <JobProgress progress={grading.progress} label={t('assessGrading')} />
        <p className="aha-hint">{t('assessGradingHint')}</p>
        <ErrorLine error={error || attempt.error ? (error || new Error(attempt.error)) : null} />
      </section>
    </div>
  }
  return <Report data={data} t={t} api={api} navigate={navigate} onReload={reload} />
}

function Setup({ data, generating, error, onReload, courseList }) {
  const { api, t, navigate } = useApp()
  const { exam } = data
  const [title, setTitle] = useState(exam.title ?? '')
  const [courseId, setCourseId] = useState(exam.courseId ?? '')
  const [duration, setDuration] = useState(exam.durationMinutes ?? 60)
  const [startAt, setStartAt] = useState(toLocalInput(exam.startAt))
  const [deadlineAt, setDeadlineAt] = useState(toLocalInput(exam.deadlineAt))
  const [instructions, setInstructions] = useState(exam.instructions ?? '')
  const [saving, setSaving] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [localError, setLocalError] = useState(null)
  const [generatingCount, setGeneratingCount] = useState(10)
  const [focus, setFocus] = useState('')
  const [layout, setLayout] = useState(null)
  const preparing = useRef(new Map())
  const fileInput = useRef(null)

  useEffect(() => {
    setTitle(exam.title ?? '')
    setCourseId(exam.courseId ?? '')
  }, [exam.id])

  async function save() {
    setSaving(true); setLocalError(null)
    try {
      await api.call('assessment/update', {
        examId: exam.id, title, durationMinutes: Number(duration) || 60,
        startAt: startAt || '', deadlineAt: deadlineAt || '',
        instructions, passScore: exam.passScore ?? 0, source: exam.source ?? 'manual',
        courseId: courseId || '',
      })
      onReload()
    } catch (failure) { setLocalError(failure) } finally { setSaving(false) }
  }

  const hasFiles = (exam.files ?? []).length > 0

  async function prepareLayouts(entries) {
    const pending = entries.filter(entry => entry.file && entry.file.kind === 'pdf' && !entry.file.layout)
    if (!pending.length) return true
    setLayout({ running: true, page: 0, pages: pending[0].file.pages || 0, stage: 'transcribe' })
    try {
      for (const entry of pending) {
        const key = `${exam.id}/${entry.file.stored}`
        let task = preparing.current.get(key)
        if (!task) {
          task = prepareExamPdf({
            api, examId: exam.id, file: entry.file, localFile: entry.localFile,
            onProgress: info => setLayout({ running: true, ...info }),
          })
          preparing.current.set(key, task)
          task.catch(() => undefined).finally(() => preparing.current.delete(key))
        }
        await task
      }
      setLayout({ running: false, done: true, pages: pending[0].file.pages || 0 })
      onReload()
      return true
    } catch (failure) {
      setLayout({ running: false, error: failure })
      return false
    }
  }

  async function ensureLayoutsReady() {
    const pending = (exam.files ?? []).filter(file => file.kind === 'pdf' && !file.layout)
    if (!pending.length) return true
    return prepareLayouts(pending.map(file => ({ file })))
  }

  // Opening an exam whose PDF was uploaded before this version (or whose
  // transcription was interrupted) restores the layout from the stored
  // original automatically, so the very first click on generate waits for it.
  const layoutKey = (exam.files ?? []).map(file => `${file.stored}:${file.layout ? 1 : 0}`).join(',')
  useEffect(() => {
    const pending = (exam.files ?? []).filter(file => file.kind === 'pdf' && !file.layout)
    if (!pending.length) return
    prepareLayouts(pending.map(file => ({ file })))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [exam.id, layoutKey])

  async function generate() {
    setLocalError(null)
    if (hasFiles) {
      const ready = await ensureLayoutsReady()
      if (!ready) {
        setLocalError(new Error(t('assessLayoutBlocked')))
        return
      }
    }
    // Uploaded papers define their own question count: never send a fixed
    // count or a focus filter that could narrow the source exam.
    const request = hasFiles
      ? { examId: exam.id }
      : { examId: exam.id, count: generatingCount, focus }
    await generating.run('assessment/generate', request)
      .then(() => onReload())
      .catch(() => {})
      .finally(() => onReload())
  }

  async function upload(files) {
    const list = Array.from(files ?? [])
    if (!list.length) return
    setUploading(true); setLocalError(null)
    try {
      for (const file of list) {
        // An editable exam may already have generated items; uploading new
        // material simply keeps them until the user regenerates or edits.

        if (!file.size) throw new Error(t('assessEmptyFile'))
        if (file.size > UPLOAD_MAX_BYTES) throw new Error(t('assessTooLarge'))
        const begin = await api.call('upload/begin', {
          mode: 'assessment', materialId: exam.id, name: file.name, size: file.size, chunkBytes: UPLOAD_CHUNK_BYTES,
        })
        const uploadId = begin.uploadId
        try {
          for (let index = 0; index < begin.chunkCount; index += 1) {
            const start = index * begin.chunkBytes
            const end = Math.min(file.size, start + begin.chunkBytes)
            const base64 = await base64OfBlob(file.slice(start, end))
            await api.call('upload/chunk', { uploadId, index, base64 })
          }
        } catch (failure) {
          await api.call('upload/abort', { uploadId }).catch(() => undefined)
          throw failure
        }
        const committed = await api.follow(await api.call('upload/commit', { uploadId }))
        const saved = committed?.file
        if (saved?.kind === 'pdf') {
          const ready = await prepareLayouts([{ file: saved, localFile: file }])
          if (!ready) throw new Error(t('assessLayoutBlocked'))
        }
      }
      onReload()
    } catch (failure) { setLocalError(failure) } finally { setUploading(false) }
  }

  async function startExam() {
    setLocalError(null)
    try {
      await api.call('assessment/start', { examId: exam.id })
      // The route key includes params: changing only the exam id leaves the
      // already-mounted AssessmentScreen showing its cached pre-start view.
      // A fresh key remounts the screen and loads the new in-progress attempt.
      navigate('assessment', { examId: exam.id, started: Date.now() })
    } catch (failure) { setLocalError(failure) }
  }

  const ready = exam.items?.length > 0
  return <>
    <div className="aha-spread">
      <div>
        <h2 className="aha-title">{exam.title}</h2>
        <p className="aha-hint">{t('assessSetupHint')}</p>
      </div>
      <span className="aha-badge">{t(`assessStatus_${exam.status}`)}</span>
    </div>

    <section className="aha-card aha-assessForm">
      <h3 className="aha-cardTitle">{t('assessSettings')}</h3>
      <div className="aha-assessGrid">
        <label className="aha-assessField"><span>{t('assessTitle')}</span>
          <input className="aha-input" value={title} onChange={event => setTitle(event.target.value)} />
        </label>
        <label className="aha-assessField"><span>{t('assessCourse')}</span>
          <select className="aha-select" value={courseId} onChange={event => setCourseId(event.target.value)}>
            <option value="">{t('assessNoCourse')}</option>
            {courseList.map(course => <option key={course.id} value={course.id}>{course.title}</option>)}
          </select>
        </label>
        <label className="aha-assessField"><span>{t('assessDuration')}</span>
          <input className="aha-input" type="number" min="1" max="600" value={duration} onChange={event => setDuration(event.target.value)} />
        </label>
        <label className="aha-assessField"><span>{t('assessStartAt')}</span>
          <input className="aha-input" type="datetime-local" value={startAt} onChange={event => setStartAt(event.target.value)} />
        </label>
        <label className="aha-assessField"><span>{t('assessDeadlineAt')}</span>
          <input className="aha-input" type="datetime-local" value={deadlineAt} onChange={event => setDeadlineAt(event.target.value)} />
        </label>
      </div>
      <label className="aha-assessField"><span>{t('assessInstructions')}</span>
        <textarea className="aha-textarea" rows={2} value={instructions} onChange={event => setInstructions(event.target.value)} />
      </label>
      <div className="aha-row">
        <button type="button" className="aha-btn" disabled={saving} onClick={save}>{saving ? <span className="aha-spinner" /> : null}{t('assessSaveSettings')}</button>
        <span className="aha-hint">{t('assessCourseLabel')}：{exam.courseTitle || t('assessNoCourse')}</span>
      </div>
      <ErrorLine error={localError} />
    </section>

    <section className="aha-card">
      <h3 className="aha-cardTitle">{t('assessMaterials')}</h3>
      <p className="aha-hint">{t('assessMaterialsHint')}</p>
      <div className="aha-row">
        <button type="button" className="aha-btn" disabled={uploading} onClick={() => fileInput.current?.click()}>
          {uploading ? <span className="aha-spinner" /> : <Icon name="upload" size={16} />}{t('assessUpload')}
        </button>
        <input ref={fileInput} type="file" accept={ACCEPT} multiple hidden onChange={event => { upload(event.target.files); event.target.value = '' }} />
      </div>
      <div className="aha-assessFiles">
        {(exam.files ?? []).map(file => <div key={file.stored || file.name} className="aha-assessFile">
          <span className="aha-assessFileIcon"><Icon name="folder" size={16} /></span>
          <div className="aha-assessFileBody">
            <strong>{file.name}</strong>
            <span className="aha-hint">{t('assessFileMeta', { kind: file.kind, pages: file.pages || 0, kb: Math.max(1, Math.round((file.sizeBytes || 0) / 1024)) })}{file.layout ? ` · ${t('assessLayoutReady')}` : file.extracted ? ` · ${t('assessExtracted')}` : ''}</span>
            {file.warning && !file.layout ? <span className="aha-assessWarn">{file.warning}</span> : null}
          </div>
        </div>)}
        {(exam.files ?? []).length === 0 ? <span className="aha-hint">{t('assessNoFiles')}</span> : null}
      </div>
    </section>

    <section className="aha-card">
      <h3 className="aha-cardTitle">{t(hasFiles ? 'assessGenerateFromFilesTitle' : 'assessGenerateTitle')}</h3>
      <p className="aha-hint">{t(hasFiles ? 'assessGenerateFromFilesHint' : 'assessGenerateHint')}</p>
      {layout?.running ? <p className="aha-assessLayoutStatus" role="status">
        <span className="aha-spinner" />{layout.stage === 'figure'
          ? t('assessLayoutFigure', { page: layout.page || 0, pages: layout.pages || 0, figure: layout.figure || '' })
          : t('assessLayoutWorking', { page: layout.page || 0, pages: layout.pages || 0 })}
      </p> : null}
      {layout?.error ? <p className="aha-assessWarn" role="alert">{t('assessLayoutError', { message: layout.error?.message || String(layout.error) })}</p> : null}
      {hasFiles ? <div className="aha-row aha-assessGenerateRow">
        <span className="aha-assessAllQuestions" role="status"><Icon name="folder" size={16} />{t('assessAllQuestionsNotice', { count: exam.files?.length ?? 0 })}</span>
        <button type="button" className="aha-btn" data-kind="primary" disabled={generating.running || uploading || saving || layout?.running} onClick={generate}>
          {generating.running ? <span className="aha-spinner" /> : <Icon name="spark" size={16} />}{t(generating.running ? 'assessOrganizing' : 'assessOrganizeAll')}
        </button>
      </div> : <div className="aha-row aha-assessGenerateRow">
        <label className="aha-assessField"><span>{t('assessCount')}</span>
          <input className="aha-input" type="number" min="1" max="50" value={generatingCount} onChange={event => setGeneratingCount(Number(event.target.value) || 10)} />
        </label>
        <label className="aha-assessField aha-grow"><span>{t('assessFocus')}</span>
          <input className="aha-input" value={focus} placeholder={t('assessFocusPlaceholder')} onChange={event => setFocus(event.target.value)} />
        </label>
        <button type="button" className="aha-btn" data-kind="primary" disabled={generating.running || uploading || saving} onClick={generate}>
          {generating.running ? <span className="aha-spinner" /> : <Icon name="spark" size={16} />}{t(generating.running ? 'assessGenerating' : 'assessGenerate')}
        </button>
      </div>}
      {generating.running ? <JobProgress progress={generating.progress} label={t(hasFiles ? 'assessOrganizing' : 'assessGenerating')} /> : null}
      <ErrorLine error={error || generating.error} />
    </section>

    <section className="aha-card">
      <div className="aha-spread">
        <h3 className="aha-cardTitle">{t('assessQuestions')}（{exam.items?.length ?? 0} {t('assessQuestionsUnit')} · {exam.totalPoints || 0} {t('assessPointsUnit')}）</h3>
        {ready ? <button type="button" className="aha-btn" data-kind="primary" onClick={startExam}>{t('assessStart')}</button> : null}
      </div>
      {ready ? <div className="aha-assessQuestionList">
        {exam.items.map(item => <div key={item.id} className="aha-assessQuestionPreview">
          <div className="aha-spread">
            <strong>{item.number}. {t(`assessKind_${item.kind}`)}</strong>
            <span className="aha-hint">{item.points} {t('assessPointsUnit')}</span>
          </div>
          <RichText text={item.prompt} compact />
          {item.svg || item.plot ? <ItemFigure svg={item.svg} plot={item.plot} /> : null}
          <ItemMedia item={item} api={api} examId={exam.id} />
        </div>)}
      </div> : <p className="aha-hint">{t('assessNoQuestions')}</p>}
    </section>
  </>
}

function toLocalInput(value) {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const pad = n => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function Sitting({ data, t, api, navigate, onSubmitted }) {
  const { exam, attempt } = data
  const [answers, setAnswers] = useState(() => ({ ...(attempt.answers ?? {}) }))
  const answersRef = useRef(answers)
  answersRef.current = answers
  const [now, setNow] = useState(() => Date.now())
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState(null)
  const [savingId, setSavingId] = useState(null)
  const timers = useRef({})
  const submittedRef = useRef(false)
  const fallbackDeadline = useMemo(() => Date.now() + (exam.durationMinutes || 60) * 60000, [exam.id])
  const deadline = attempt.deadlineAt ? new Date(attempt.deadlineAt).getTime() : fallbackDeadline
  const remaining = deadline - now

  useEffect(() => {
    const interval = setInterval(() => setNow(Date.now()), 500)
    return () => clearInterval(interval)
  }, [])

  async function saveAnswer(itemId, value, immediate = false) {
    if (submittedRef.current) return
    setAnswers(previous => {
      const next = { ...previous, [itemId]: value }
      answersRef.current = next
      return next
    })
    clearTimeout(timers.current[itemId])
    const doSave = async () => {
      if (submittedRef.current) return
      setSavingId(itemId)
      try {
        await api.call('assessment/answer', { examId: exam.id, itemId, answer: value })
      } catch (failure) {
        if (!submittedRef.current) setError(failure)
      } finally {
        setSavingId(null)
      }
    }
    if (immediate) await doSave()
    else timers.current[itemId] = setTimeout(doSave, 900)
  }

  async function submit(autoSubmit = false) {
    if (submittedRef.current) return
    submittedRef.current = true
    setSubmitting(true); setError(null)
    Object.values(timers.current).forEach(clearTimeout)
    try {
      // Submission is persisted immediately; grading runs as a durable host
      // job, so we do not hold the sitting screen on api.follow. Reloading
      // shows the grading state and attaches to the same job.
      await api.call('assessment/submit', { examId: exam.id, answers: answersRef.current, auto: autoSubmit })
      onSubmitted()
    } catch (failure) {
      submittedRef.current = false
      setError(failure)
      onSubmitted()
    } finally {
      setSubmitting(false)
    }
  }

  useEffect(() => {
    if (remaining <= 0 && !submittedRef.current) submit(true)
  }, [remaining])

  const answeredCount = exam.items.filter(item => {
    const value = answers[item.id]
    if (Array.isArray(value)) return value.length > 0
    return value !== undefined && value !== null && String(value).trim() !== ''
  }).length

  return <>
    <div className="aha-assessSittingHead">
      <div>
        <h2 className="aha-title">{exam.title}</h2>
        <p className="aha-hint aha-assessSittingMeta">
          <span>{t('assessAnswered', { done: answeredCount, total: exam.items.length })}</span>
          {/* The save indicator lives in this fixed-height header line. It used
              to be rendered under the question card, which grew the page while
              the pointer was pressed on the sticky submit bar and moved the
              button out from under the click. */}
          <span className="aha-assessSaved" role="status" aria-live="polite">{savingId ? t('assessSaving') : ''}</span>
        </p>
      </div>
      <div className="aha-assessTimer" data-urgent={remaining <= 60000 ? 'true' : undefined} aria-live="polite">
        <span>{t('assessTimeLeft')}</span><strong>{clock(remaining)}</strong>
      </div>
    </div>
    {exam.instructions ? <section className="aha-card"><RichText text={exam.instructions} compact /></section> : null}
    <div className="aha-assessQuestions">
      {exam.items.map(item => <section key={item.id} className="aha-card aha-assessQuestion">
        <div className="aha-spread">
          <strong>{item.number}. {t(`assessKind_${item.kind}`)}</strong>
          <span className="aha-hint">{item.points} {t('assessPointsUnit')}</span>
        </div>
        <RichText text={item.prompt} />
        {item.svg || item.plot ? <ItemFigure svg={item.svg} plot={item.plot} /> : null}
        <ItemMedia item={item} api={api} examId={exam.id} />
        <AnswerInput item={item} value={answers[item.id]} onChange={value => saveAnswer(item.id, value)} onBlur={value => saveAnswer(item.id, value, true)} t={t} />
      </section>)}
    </div>
    <div className="aha-assessSubmitBar">
      <span className="aha-hint">{t('assessSubmitHint')}</span>
      <button type="button" className="aha-btn" data-kind="primary" disabled={submitting} onClick={() => submit(false)}>
        {submitting ? <span className="aha-spinner" /> : null}{t('assessSubmit')}
      </button>
    </div>
    <ErrorLine error={error} />
  </>
}

function AnswerInput({ item, value, onChange, onBlur, t }) {
  if (item.kind === 'choice') {
    return <div className="aha-assessOptions">
      {item.options.map((option, index) => {
        const letter = String.fromCharCode(65 + index)
        const selected = String(value ?? '').toUpperCase() === letter
        return <label key={letter} className="aha-assessOption" data-active={selected ? 'true' : undefined}>
          <input type="radio" name={`q-${item.id}`} checked={selected} onChange={() => onChange(letter)} />
          <span className="aha-assessOptionKey">{letter}</span>
          <span className="aha-assessOptionText"><RichText text={option} compact /></span>
        </label>
      })}
    </div>
  }
  if (item.kind === 'multi') {
    const current = Array.isArray(value) ? value : []
    return <div className="aha-assessOptions">
      {item.options.map((option, index) => {
        const letter = String.fromCharCode(65 + index)
        const selected = current.includes(letter)
        return <label key={letter} className="aha-assessOption" data-active={selected ? 'true' : undefined}>
          <input type="checkbox" checked={selected} onChange={event => onChange(event.target.checked ? [...current, letter] : current.filter(entry => entry !== letter))} />
          <span className="aha-assessOptionKey">{letter}</span>
          <span className="aha-assessOptionText"><RichText text={option} compact /></span>
        </label>
      })}
    </div>
  }
  if (item.kind === 'order') {
    const letters = item.options.map((_, index) => String.fromCharCode(65 + index))
    const given = Array.isArray(value) ? value.map(entry => String(entry).toUpperCase()) : []
    const current = [...new Set(given.filter(letter => letters.includes(letter)))]
    const order = [...current, ...letters.filter(letter => !current.includes(letter))]
    const move = (index, delta) => {
      const target = index + delta
      if (target < 0 || target >= order.length) return
      const next = [...order]
      ;[next[index], next[target]] = [next[target], next[index]]
      onChange(next)
      onBlur(next)
    }
    return <div className="aha-assessOrder">
      <span className="aha-hint">{t('assessOrderHint')}</span>
      {order.map((letter, index) => {
        const optionIndex = letters.indexOf(letter)
        return <div key={letter} className="aha-assessOrderRow">
          <span className="aha-assessOrderRank">{index + 1}</span>
          <span className="aha-assessOptionKey">{letter}</span>
          <span className="aha-assessOptionText"><RichText text={item.options[optionIndex] ?? letter} compact /></span>
          <span className="aha-assessOrderActions">
            <button type="button" className="aha-btn" data-size="sm" data-kind="ghost" disabled={index === 0} aria-label={t('assessMoveUp')} title={t('assessMoveUp')} onClick={() => move(index, -1)}>↑</button>
            <button type="button" className="aha-btn" data-size="sm" data-kind="ghost" disabled={index === order.length - 1} aria-label={t('assessMoveDown')} title={t('assessMoveDown')} onClick={() => move(index, 1)}>↓</button>
          </span>
        </div>
      })}
    </div>
  }
  if (item.kind === 'number') {
    return <div className="aha-row"><input className="aha-input aha-assessAnswerInput" inputMode="decimal" value={value ?? ''} placeholder={t('assessNumberPlaceholder')} onChange={event => onChange(event.target.value)} onBlur={event => onBlur(event.target.value)} />{item.unit ? <span className="aha-hint">{item.unit}</span> : null}</div>
  }
  if (item.kind === 'blank') {
    return <input className="aha-input" value={value ?? ''} placeholder={t('assessBlankPlaceholder')} onChange={event => onChange(event.target.value)} onBlur={event => onBlur(event.target.value)} />
  }
  return <textarea className="aha-textarea aha-assessWork" rows={item.kind === 'work' ? 6 : 3} value={value ?? ''} placeholder={t(item.kind === 'work' ? 'assessWorkPlaceholder' : 'assessShortPlaceholder')} onChange={event => onChange(event.target.value)} onBlur={event => onBlur(event.target.value)} />
}

function Report({ data, t, api, navigate, onReload }) {
  const { exam, attempt, report } = data
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(null)
  const results = report?.results ?? []
  const score = attempt.score ?? 0
  const maxScore = attempt.maxScore || exam.totalPoints || 0
  const passScore = exam.passScore || 0
  const degraded = attempt.status === 'grading_failed' || report?.degraded === true
  const passed = !degraded && passScore > 0 && score >= passScore
  const totalRated = results.filter(entry => entry.grade && entry.grade.max > 0).length

  async function regrade() {
    setBusy(true); setError(null)
    try {
      await api.run('assessment/regrade', { examId: exam.id })
      onReload()
    } catch (failure) { setError(failure); onReload() } finally { setBusy(false) }
  }

  async function reset() {
    setBusy(true); setError(null)
    try {
      await api.call('assessment/reset', { examId: exam.id })
      onReload()
    } catch (failure) { setError(failure) } finally { setBusy(false) }
  }

  return <>
    <BackButton t={t} navigate={navigate} />
    {degraded ? <section className="aha-card aha-assessFailure" role="alert">
      <strong>{t('assessGradingFailedTitle')}</strong>
      <p className="aha-hint">{t('assessGradingFailedHint')}</p>
      {attempt.error ? <p className="aha-assessWarn">{attempt.error}</p> : null}
      {report?.notice ? <p className="aha-hint">{report.notice}</p> : null}
    </section> : null}
    <section className="aha-card aha-assessReportHead" data-passed={passed ? 'true' : undefined}>
      <div>
        <span className="aha-hint">{t('assessReportTitle')}</span>
        <h2 className="aha-title">{exam.title}</h2>
        <p className="aha-hint">{degraded ? t('assessGradedByAuto') : t('assessGradedBy', { by: attempt.gradedBy || 'agent' })}</p>
      </div>
      <div className="aha-assessReportScore">
        <strong>{score}</strong><span>/ {maxScore}</span>
        {!degraded && passScore > 0 ? <span className="aha-badge" data-tone={passed ? 'good' : 'bad'}>{t(passed ? 'assessPassed' : 'assessNotPassed')}</span> : null}
        {degraded ? <span className="aha-badge" data-tone="warn">{t('assessStatus_grading_failed')}</span> : null}
        {degraded ? <span className="aha-hint aha-assessObjectiveOnly">{t('assessObjectiveOnly')}</span> : null}
      </div>
    </section>
    {attempt.feedback ? <section className="aha-card"><h3 className="aha-cardTitle">{t('assessOverallFeedback')}</h3><RichText text={attempt.feedback} /></section> : null}
    <div className="aha-assessQuestionList">
      {results.map(({ item, answer, grade, points, max }) => <section key={item.id} className="aha-card aha-assessResult">
        <div className="aha-spread">
          <strong>{item.number}. {t(`assessKind_${item.kind}`)}</strong>
          <span className="aha-assessResultPoints" data-tone={points >= max ? 'good' : points > 0 ? 'warn' : 'bad'}>{points} / {max} {t('assessPointsUnit')}</span>
        </div>
        <RichText text={item.prompt} />
        {item.svg || item.plot ? <ItemFigure svg={item.svg} plot={item.plot} /> : null}
        <ItemMedia item={item} api={api} examId={exam.id} />
        <div className="aha-assessAnswerBox">
          <span className="aha-hint">{t('assessYourAnswer')}</span>
          <RichText text={formatStudentAnswer(answer, item, t)} compact />
        </div>
        {grade?.feedback ? <div className="aha-assessFeedbackBox"><span className="aha-hint">{t('assessQuestionFeedback')}</span><RichText text={grade.feedback} compact /></div> : null}
        {grade?.reference ? <div className="aha-assessReferenceBox"><span className="aha-hint">{t('assessReference')}</span><RichText text={grade.reference} compact /></div> : null}
        {grade?.keyPoints?.length ? <div className="aha-assessKeyPoints"><span className="aha-hint">{t('assessKeyPoints')}</span><ul>{grade.keyPoints.map((point, index) => <li key={index}>{point}</li>)}</ul></div> : null}
        {grade?.needsReview ? <span className="aha-assessWarn">{t('assessNeedsReview')}</span> : null}
      </section>)}
    </div>
    <div className="aha-row">
      <button type="button" className="aha-btn" disabled={busy} onClick={regrade}>{busy ? <span className="aha-spinner" /> : <Icon name="spark" size={16} />}{t('assessRegrade')}</button>
      <button type="button" className="aha-btn" data-kind="ghost" disabled={busy} onClick={reset}>{t('assessReset')}</button>
      <span className="aha-hint">{t('assessRatedCount', { done: totalRated, total: results.length })}</span>
    </div>
    <ErrorLine error={error} />
  </>
}

function formatStudentAnswer(answer, item, t = key => key) {
  if (answer === undefined || answer === null || answer === '') return t('assessNoAnswer')
  if (Array.isArray(answer) && answer.length === 0) return t('assessNoAnswer')
  const optionLabel = letter => {
    const index = String(letter).toUpperCase().charCodeAt(0) - 65
    const text = item.options?.[index]
    return text ? `${String(letter).toUpperCase()}. ${text}` : String(letter)
  }
  if (item.kind === 'choice') return optionLabel(answer)
  if (item.kind === 'multi') return (Array.isArray(answer) ? answer : [answer]).map(optionLabel).join('、')
  if (item.kind === 'order') return (Array.isArray(answer) ? answer : [answer]).map(optionLabel).join(' → ')
  if (Array.isArray(answer)) return answer.join('、')
  return String(answer)
}

