const frozenDates = new Map([
  ['2026-12-24', 'Year-end change freeze'],
  ['2026-12-25', 'Year-end change freeze'],
  ['2026-12-26', 'Year-end change freeze'],
  ['2026-12-27', 'Year-end change freeze'],
  ['2026-12-28', 'Year-end change freeze'],
  ['2026-12-29', 'Year-end change freeze'],
  ['2026-12-30', 'Year-end change freeze'],
  ['2026-12-31', 'Year-end change freeze'],
  ['2027-01-01', 'Year-end change freeze'],
])
const isoDate = date => date.toISOString().slice(0, 10)
const monthName = new Intl.DateTimeFormat('en', {month: 'long', year: 'numeric', timeZone: 'UTC'})
const fullDate = new Intl.DateTimeFormat('en', {dateStyle: 'full', timeZone: 'UTC'})
const atUTC = (year, month, day) => new Date(Date.UTC(year, month, day))

export function evaluate(date, time) {
  if (frozenDates.has(isoDate(date))) return {allowed: false, reason: frozenDates.get(isoDate(date))}
  if (date.getUTCDay() === 0 || date.getUTCDay() === 6) return {allowed: false, reason: 'Weekend closure'}
  if (time < '09:00' || time >= '17:00') return {allowed: false, reason: 'Outside 09:00–17:00 UTC'}
  return {allowed: true, reason: 'Within weekday deployment hours'}
}

export const policy = `apiVersion: calendargate.ahmershah.dev/v1alpha1
kind: ChangeFreeze
metadata:
  name: production-window
spec:
  selector:
    namespaces: [production]
    labelSelector:
      matchLabels:
        release-tier: protected
  businessHours:
    days: [Monday, Tuesday, Wednesday, Thursday, Friday]
    start: "09:00"
    end: "17:00"
    timeZone: UTC
  extraDates:
${Array.from(frozenDates.keys(), date => `    - "${date}"`).join('\n')}
  action: Block`

function mount() {
  const byId = id => document.getElementById(id)
  const calendar = byId('calendar')
  const time = byId('time')
  let selected = atUTC(2026, 11, 24)
  let month = atUTC(2026, 11, 1)

  function renderDecision() {
    const valid = time.validity.valid
    const outcome = valid ? evaluate(selected, time.value) : {allowed: false, reason: 'Enter a time to evaluate the rollout'}
    byId('evaluation').dataset.state = valid ? (outcome.allowed ? 'open' : 'frozen') : 'pending'
    byId('decision').textContent = valid ? (outcome.allowed ? 'Rollout allowed' : 'Rollout blocked') : 'Time required'
    byId('reason').textContent = outcome.reason
  }

  function renderCalendar(focus = false) {
    byId('month').textContent = monthName.format(month)
    calendar.replaceChildren()
    const year = month.getUTCFullYear()
    const index = month.getUTCMonth()
    const offset = (month.getUTCDay() + 6) % 7
    const last = atUTC(year, index + 1, 0).getUTCDate()
    const cells = 7 * Math.ceil((last + offset) / 7)
    let focused
    for (let cell = 0; cell < cells; cell++) {
      const day = cell - offset + 1
      const date = atUTC(year, index, day)
      const visible = day > 0 && day <= last
      const control = document.createElement(visible ? 'button' : 'span')
      control.textContent = date.getUTCDate()
      control.className = 'day'
      if (visible) {
        const active = isoDate(date) === isoDate(selected)
        const open = evaluate(date, '12:00').allowed
        control.type = 'button'
        control.dataset.state = open ? 'open' : 'frozen'
        control.setAttribute('aria-label', `${fullDate.format(date)}, ${open ? 'open during business hours' : 'frozen all day'}`)
        control.setAttribute('aria-pressed', String(active))
        control.tabIndex = active ? 0 : -1
        if (active) focused = control
        control.addEventListener('click', () => select(date, true))
      } else {
        control.classList.add('outside')
        control.setAttribute('aria-hidden', 'true')
      }
      calendar.append(control)
    }
    if (focus) focused?.focus()
    renderDecision()
  }

  function select(date, focus) {
    selected = date
    month = atUTC(date.getUTCFullYear(), date.getUTCMonth(), 1)
    renderCalendar(focus)
  }

  function moveMonth(delta) {
    const year = month.getUTCFullYear()
    const target = month.getUTCMonth() + delta
    const last = atUTC(year, target + 1, 0).getUTCDate()
    select(atUTC(year, target, Math.min(last, selected.getUTCDate())), false)
  }

  calendar.addEventListener('keydown', event => {
    const offsets = {ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7}
    const offset = offsets[event.key]
    if (!offset) return
    event.preventDefault()
    select(atUTC(month.getUTCFullYear(), month.getUTCMonth(), selected.getUTCDate() + offset), true)
  })
  byId('previous').addEventListener('click', () => moveMonth(-1))
  byId('next').addEventListener('click', () => moveMonth(1))
  time.addEventListener('input', renderDecision)
  byId('yaml').textContent = policy
  byId('copy').addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(policy)
      byId('copy-status').textContent = 'Policy copied to clipboard'
      byId('copy').textContent = 'Copied'
    } catch {
      const range = document.createRange()
      range.selectNodeContents(byId('yaml'))
      const selection = window.getSelection()
      selection.removeAllRanges()
      selection.addRange(range)
      byId('copy-status').textContent = 'Policy selected. Use your keyboard to copy.'
      byId('copy').textContent = 'YAML selected'
    }
  })
  renderCalendar()
}

if (typeof document !== 'undefined') mount()
