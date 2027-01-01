// Standalone exam system: create a timed assessment, attach a course or
// documents, let agent.run author the questions, then sit the exam and receive
// an agent-graded report.
import { useRef, useState } from 'react'

import { useApp, useJob, useLoad } from '../hooks.js'
import { ErrorLine, JobProgress, Spinner } from '../components.jsx'
import { Icon } from '../icons.jsx'
import { RichText } from '../markdown.jsx'

const emptyForm = { title: '', courseId: '', durationMinutes: 60, passScore: 0, startAt: '', deadlineAt: '', instructions: '' }

export function AssessmentsScreen() {
  const { api, t, navigate } = useApp()
  const loaded = useLoad(() => api.call('assessment/list'), [])
  const courses = useLoad(() => api.call('course/list'), [])
  const [form, setForm] = useState(emptyForm)
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState(null)
  const [busy, setBusy] = useState(false)
  const exams = loaded.value?.exams ?? []
  const courseList = Array.isArray(courses.value) ? courses.value : (courses.value?.courses ?? [])

  function update(key, value) { setForm(previous => ({ ...previous, [key]: value })) }

  async function create() {
    setError(null)
    if (!form.title.trim()) { setError(new Error(t('assessTitleRequired'))); return }
    setBusy(true)
    try {
      const result = await api.call('assessment/create', {
        title: form.title.trim(),
        courseId: form.courseId,
        durationMinutes: Number(form.durationMinutes) || 60,
        passScore: Number(form.passScore) || 0,
        startAt: form.startAt || '',
        deadlineAt: form.deadlineAt || '',
        instructions: form.instructions,
        source: form.courseId ? 'course' : 'manual',
      })
      setCreating(false)
      setForm(emptyForm)
      navigate('assessment', { examId: result.exam?.id ?? result.examId })
    } catch (failure) {
      setError(failure)
    } finally {
      setBusy(false)
    }
  }

  async function remove(exam) {
    setError(null)
    setBusy(true)
    try {
      await api.call('assessment/delete', { examId: exam.id })
      loaded.reload()
    } catch (failure) {
      setError(failure)
    } finally {
      setBusy(false)
    }
  }

  return <div className="aha-page aha-assessPage">
    <div className="aha-spread">
      <div>
        <h2 className="aha-title">{t('assessPageTitle')}</h2>
        <p className="aha-hint">{t('assessPageHint')}</p>
      </div>
      <button type="button" className="aha-btn" data-kind="primary" onClick={() => setCreating(value => !value)}>
        <Icon name="plus" size={16} />{t('assessNew')}
      </button>
    </div>

    {creating ? <section className="aha-card aha-assessForm">
      <h3 className="aha-cardTitle">{t('assessNew')}</h3>
      <div className="aha-assessGrid">
        <label className="aha-assessField"><span>{t('assessTitle')}</span>
          <input className="aha-input" value={form.title} placeholder={t('assessTitlePlaceholder')} onChange={event => update('title', event.target.value)} />
        </label>
        <label className="aha-assessField"><span>{t('assessCourse')}</span>
          <select className="aha-select" value={form.courseId} onChange={event => update('courseId', event.target.value)}>
            <option value="">{t('assessNoCourse')}</option>
            {courseList.map(course => <option key={course.id} value={course.id}>{course.title}</option>)}
          </select>
        </label>
        <label className="aha-assessField"><span>{t('assessDuration')}</span>
          <input className="aha-input" type="number" min="1" max="600" value={form.durationMinutes} onChange={event => update('durationMinutes', event.target.value)} />
        </label>
        <label className="aha-assessField"><span>{t('assessPassScore')}</span>
          <input className="aha-input" type="number" min="0" value={form.passScore} onChange={event => update('passScore', event.target.value)} />
        </label>
        <label className="aha-assessField"><span>{t('assessStartAt')}</span>
          <input className="aha-input" type="datetime-local" value={form.startAt} onChange={event => update('startAt', event.target.value)} />
        </label>
        <label className="aha-assessField"><span>{t('assessDeadlineAt')}</span>
          <input className="aha-input" type="datetime-local" value={form.deadlineAt} onChange={event => update('deadlineAt', event.target.value)} />
        </label>
      </div>
      <label className="aha-assessField"><span>{t('assessInstructions')}</span>
        <textarea className="aha-textarea" rows={3} value={form.instructions} placeholder={t('assessInstructionsPlaceholder')} onChange={event => update('instructions', event.target.value)} />
      </label>
      <ErrorLine error={error} />
      <div className="aha-row">
        <button type="button" className="aha-btn" data-kind="primary" disabled={busy} onClick={create}>{busy ? <span className="aha-spinner" /> : null}{t('assessCreate')}</button>
        <button type="button" className="aha-btn" data-kind="ghost" onClick={() => setCreating(false)}>{t('cancel')}</button>
      </div>
    </section> : null}

    {loaded.error && !loaded.value ? <ErrorLine error={loaded.error} /> : null}
    {!loaded.value && loaded.loading ? <Spinner label={t('loading')} /> : null}
    {loaded.value && exams.length === 0 ? <section className="aha-card aha-empty">
      <p>{t('assessEmpty')}</p>
      <p className="aha-hint">{t('assessEmptyHint')}</p>
    </section> : null}
    <div className="aha-grid">
      {exams.map(exam => <section key={exam.id} className="aha-card aha-assessCard" data-click="true" onClick={() => navigate('assessment', { examId: exam.id })}>
        <div className="aha-spread">
          <h3 className="aha-cardTitle">{exam.title}</h3>
          <span className="aha-badge" data-tone={exam.attemptStatus === 'graded' ? 'good' : exam.attemptStatus === 'grading' ? 'warn' : 'muted'}>{t(`assessStatus_${exam.attemptStatus || exam.status}`)}</span>
        </div>
        <p className="aha-hint">{exam.courseTitle || t('assessNoCourse')}</p>
        <p className="aha-hint">{t('assessMeta', { count: exam.questionCount, points: exam.totalPoints || 0, minutes: exam.durationMinutes })}</p>
        {exam.attemptStatus === 'graded' ? <p className="aha-assessScore">{t('assessScoreLine', { score: exam.score, max: exam.maxScore || exam.totalPoints })}</p> : null}
        <div className="aha-row aha-assessCardFoot">
          <button type="button" className="aha-btn" data-size="sm" onClick={event => { event.stopPropagation(); navigate('assessment', { examId: exam.id }) }}>{t('assessOpen')}</button>
          <button type="button" className="aha-btn" data-size="sm" data-kind="danger" disabled={busy} onClick={event => { event.stopPropagation(); remove(exam) }}><Icon name="trash" size={14} />{t('assessDelete')}</button>
        </div>
      </section>)}
    </div>
  </div>
}

export { RichText }
