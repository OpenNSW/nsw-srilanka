import { formatDateTime } from '@/utils/date'

// A value read from a row, as the text it shows: a string or a number as
// itself. Anything else, and an empty string, is no text.
export function asText(value: unknown): string | undefined {
  if (typeof value === 'number') return String(value)
  if (typeof value === 'string' && value !== '') return value
  return undefined
}

// A timestamp read from a row, as the date and time it shows; '-' when there
// is none or it isn't a date.
export function formatDateValue(value: unknown): string {
  const text = asText(value)
  return text ? formatDateTime(text) : '-'
}
