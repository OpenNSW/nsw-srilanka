import { useId, useState, type ChangeEvent, type FormEvent, type ReactNode } from 'react'
import { Button, Callout, Text, TextField } from '@radix-ui/themes'
import { ExclamationTriangleIcon, MagnifyingGlassIcon } from '@radix-ui/react-icons'
import { useUiLabels } from '../labels'
import { Surface } from './Surface'

// The words that depend on what is looked up. The fixed ones (Search, Searching…,
// Try Again) come from UiLabels.
export interface LookupFormCopy {
  label: string
  placeholder: string
  helper: string
  notFound: string
  error: string
}

export type LookupStatus = 'idle' | 'notFound' | 'error'

// The theme's font families: sans is the app's font (Inter), mono suits IDs and codes.
export type LookupFont = 'sans' | 'mono' | 'serif'

const FONT_CLASS: Record<LookupFont, string> = { sans: 'font-sans', mono: 'font-mono', serif: 'font-serif' }

interface LookupFormProps {
  copy: LookupFormCopy
  // Called with the trimmed value. The caller runs the lookup and reports the
  // result back through pending and status.
  onSearch: (value: string) => void
  pending?: boolean
  status?: LookupStatus
  onRetry?: () => void
  // Called when the value is edited, so the caller can clear a not-found message.
  onChange?: () => void
  // Focuses the field on mount, for a page whose only job is the lookup.
  autoFocus?: boolean
  // The field's font.
  font?: LookupFont
  // Shown at the foot of the card, such as the dashboard's link to the search tab.
  footer?: ReactNode
}

// A single exact-match lookup: one value in, and a not-found or error message
// when the caller reports one.
export function LookupForm({
  copy,
  onSearch,
  pending = false,
  status = 'idle',
  onRetry,
  onChange,
  autoFocus = false,
  font = 'sans',
  footer,
}: LookupFormProps) {
  const labels = useUiLabels()
  const [value, setValue] = useState('')
  const inputId = useId()
  const helperId = useId()
  const trimmed = value.trim()

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!trimmed || pending) return
    onSearch(trimmed)
  }

  function handleChange(event: ChangeEvent<HTMLInputElement>) {
    setValue(event.target.value)
    onChange?.()
  }

  return (
    <Surface className="border border-border p-5">
      <form onSubmit={handleSubmit} noValidate>
        <label htmlFor={inputId} className="mb-2 block text-sm font-medium text-foreground">
          {copy.label}
        </label>
        <div className="flex flex-col gap-2 sm:flex-row">
          <div className="flex-1">
            <TextField.Root
              id={inputId}
              size="3"
              className={FONT_CLASS[font]}
              placeholder={copy.placeholder}
              autoFocus={autoFocus}
              autoComplete="off"
              spellCheck={false}
              value={value}
              onChange={handleChange}
              readOnly={pending}
              color={status === 'notFound' ? 'red' : undefined}
              aria-invalid={status === 'notFound' || undefined}
              aria-describedby={helperId}
            />
          </div>
          <Button
            type="submit"
            size="3"
            className="w-full sm:w-auto"
            disabled={!trimmed || pending}
            loading={pending}
            aria-busy={pending || undefined}
          >
            <MagnifyingGlassIcon />
            {pending ? labels.searching : labels.search}
          </Button>
        </div>

        {status === 'notFound' && (
          <Text as="p" size="2" color="red" role="alert" className="mt-2 flex items-center gap-1">
            <ExclamationTriangleIcon />
            {copy.notFound}
          </Text>
        )}

        <Text as="p" id={helperId} size="2" className="mt-2 text-foreground-muted">
          {copy.helper}
        </Text>
      </form>

      {status === 'error' && (
        <Callout.Root color="red" role="alert" className="mt-4">
          <Callout.Icon>
            <ExclamationTriangleIcon />
          </Callout.Icon>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Callout.Text>{copy.error}</Callout.Text>
            {onRetry && (
              <Button type="button" variant="outline" color="gray" size="1" onClick={onRetry}>
                {labels.tryAgain}
              </Button>
            )}
          </div>
        </Callout.Root>
      )}

      {footer}
    </Surface>
  )
}
