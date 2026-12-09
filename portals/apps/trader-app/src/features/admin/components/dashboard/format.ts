// Local midnight of date's day: the start of "today" the dashboard counts from.
export function startOfLocalDay(date: Date): Date {
  const start = new Date(date)
  start.setHours(0, 0, 0, 0)
  return start
}

// A time of day as hours and minutes, for the header's "Updated hh:mm".
export function formatClock(date: Date): string {
  return date.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
}
