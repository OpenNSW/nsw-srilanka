const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

// Local midnight of date's day: the start of "today" the dashboard counts from.
export function startOfLocalDay(date: Date): Date {
  const start = new Date(date)
  start.setHours(0, 0, 0, 0)
  return start
}

// How long ago iso was, as of now, as the dashboard shows a wait: "<1 min", "12 min", "18h",
// "2d 4h". A time in the future (a clock ahead of this one) counts as no wait, and an invalid
// one shows as "-".
export function formatAge(iso: string, now: Date): string {
  const then = new Date(iso).getTime()
  if (isNaN(then)) return '-'
  const elapsed = Math.max(0, now.getTime() - then)

  if (elapsed < MINUTE) return '<1 min'
  if (elapsed < HOUR) return `${Math.floor(elapsed / MINUTE)} min`
  if (elapsed < DAY) return `${Math.floor(elapsed / HOUR)}h`
  const days = Math.floor(elapsed / DAY)
  const hours = Math.floor((elapsed % DAY) / HOUR)
  return hours > 0 ? `${days}d ${hours}h` : `${days}d`
}

// A time of day as hours and minutes, for the header's "Updated hh:mm".
export function formatClock(date: Date): string {
  return date.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
}

// A long ID cut to its first 8 and last 4 characters ("0b6f3c2e…1f34"), for a narrow column. The
// full ID belongs in the element's title.
export function shortId(id: string): string {
  return id.length > 16 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id
}
