import { formatDate, formatTime, t } from '../i18n'

/**
 * The schedule of a task, as its form shows it: a frequency and its details, turned into a cron expression. What the
 * frequencies cannot say is written as an expression (`custom`). The daemon checks it and gives the next occurrences.
 */
export type Frequency = 'minutes' | 'hourly' | 'daily' | 'weekly' | 'monthly' | 'custom'
export const FREQUENCIES: Frequency[] = ['minutes', 'hourly', 'daily', 'weekly', 'monthly', 'custom']
// The steps that divide an hour: they come every N minutes from one hour to the next too.
export const MINUTE_STEPS = [1, 2, 5, 10, 15, 20, 30]

export interface Plan {
  frequency: Frequency
  every: number
  minute: number
  /** HH:MM */
  time: string
  /** 0 (Sunday) to 6. */
  weekday: number
  day: number
  custom: string
}
export const blankPlan = (): Plan => ({ frequency: 'daily', every: 15, minute: 0, time: '03:00', weekday: 1, day: 1, custom: '' })

export function toExpression(p: Plan): string {
  const [h, m] = p.time.split(':').map(Number) as [number, number]
  switch (p.frequency) {
    case 'minutes': return p.every === 1 ? '* * * * *' : `*/${p.every} * * * *`
    case 'hourly': return `${p.minute} * * * *`
    case 'daily': return `${m} ${h} * * *`
    case 'weekly': return `${m} ${h} * * ${p.weekday}`
    case 'monthly': return `${m} ${h} ${p.day} * *`
    case 'custom': return p.custom.trim().replace(/\s+/g, ' ')
  }
}

const MACROS: Record<string, string> = { '@hourly': '0 * * * *', '@daily': '0 0 * * *', '@midnight': '0 0 * * *', '@weekly': '0 0 * * 0', '@monthly': '0 0 1 * *' }

/** The form of an expression: `custom` when no frequency says the same. */
export function toPlan(expression: string): Plan {
  const plan = { ...blankPlan(), custom: expression }
  const [min = '', hour = '', day = '', month = '', weekday = ''] = (MACROS[expression] ?? expression).split(' ')
  const number = (v: string) => /^\d{1,2}$/.test(v)
  const step = min === '*' ? 1 : Number(/^\*\/(\d+)$/.exec(min)?.[1])
  const rest = [hour, day, month, weekday].join(' ')
  if (MINUTE_STEPS.includes(step) && rest === '* * * *') return { ...plan, frequency: 'minutes', every: step }
  if (!number(min) || month !== '*') return { ...plan, frequency: 'custom' }
  if (rest === '* * * *') return { ...plan, frequency: 'hourly', minute: Number(min) }
  if (!number(hour)) return { ...plan, frequency: 'custom' }
  plan.time = `${hour.padStart(2, '0')}:${min.padStart(2, '0')}`
  if (day === '*' && weekday === '*') return { ...plan, frequency: 'daily' }
  if (day === '*' && /^[0-7]$/.test(weekday)) return { ...plan, frequency: 'weekly', weekday: Number(weekday) % 7 }
  if (number(day) && weekday === '*') return { ...plan, frequency: 'monthly', day: Number(day) }
  return { ...plan, frequency: 'custom' }
}

/** Name of a day of the week, 0 for Sunday (the 7 January 2024 is one). */
export const weekdayName = (d: number) => formatDate(new Date(2024, 0, 7 + d), { weekday: 'long' })

/** The expression in words, itself when it is a custom one. */
export function describeSchedule(expression: string): string {
  const p = toPlan(expression)
  const [h, m] = p.time.split(':').map(Number) as [number, number]
  const time = formatTime(new Date(2024, 0, 7, h, m), { hour: '2-digit', minute: '2-digit' })
  switch (p.frequency) {
    case 'minutes': return t('cron.schedule.minutes', { n: p.every }, p.every)
    case 'hourly': return t('cron.schedule.hourly', { minute: String(p.minute).padStart(2, '0') })
    case 'daily': return t('cron.schedule.daily', { time })
    case 'weekly': return t('cron.schedule.weekly', { day: weekdayName(p.weekday), time })
    case 'monthly': return t('cron.schedule.monthly', { day: p.day, time })
    case 'custom': return expression
  }
}
