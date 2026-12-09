import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { defaultUiLabels, UiLabelsProvider } from '../labels'
import { LookupForm, type LookupFormCopy, type LookupStatus } from './LookupForm'

const COPY: LookupFormCopy = {
  label: 'Thing ID',
  placeholder: 'e.g. T-123',
  helper: 'Find the ID somewhere.',
  notFound: 'Thing not found.',
  error: "Couldn't look up the thing.",
}

interface Props {
  onSearch?: (value: string) => void
  pending?: boolean
  status?: LookupStatus
  onRetry?: () => void
  onChange?: () => void
}

function renderForm(props: Props = {}) {
  const onSearch = props.onSearch ?? vi.fn()
  const result = render(
    <Theme>
      <LookupForm copy={COPY} {...props} onSearch={onSearch} />
    </Theme>,
  )
  const rerender = (next: Props) =>
    result.rerender(
      <Theme>
        <LookupForm copy={COPY} {...next} onSearch={onSearch} />
      </Theme>,
    )
  return { onSearch, rerender }
}

function input() {
  return screen.getByLabelText<HTMLInputElement>('Thing ID')
}

function button() {
  return screen.getByRole<HTMLButtonElement>('button', { name: /Search/ })
}

describe('LookupForm', () => {
  it('shows the copy it is given', () => {
    renderForm()
    expect(input().placeholder).toBe('e.g. T-123')
    expect(screen.getByText('Find the ID somewhere.')).toBeTruthy()
    expect(input().getAttribute('aria-describedby')).toBe(screen.getByText('Find the ID somewhere.').id)
  })

  it('searches the trimmed value on click and on Enter', () => {
    const { onSearch } = renderForm()
    fireEvent.change(input(), { target: { value: '  abc  ' } })
    fireEvent.click(button())
    expect(onSearch).toHaveBeenLastCalledWith('abc')

    fireEvent.submit(input().closest('form')!)
    expect(onSearch).toHaveBeenCalledTimes(2)
  })

  it('keeps Search disabled and searches nothing while the value is blank', () => {
    const { onSearch } = renderForm()
    fireEvent.change(input(), { target: { value: '   ' } })
    expect(button().disabled).toBe(true)
    fireEvent.submit(input().closest('form')!)
    expect(onSearch).not.toHaveBeenCalled()
  })

  it('locks the field and button while a search is pending', () => {
    const { onSearch, rerender } = renderForm()
    fireEvent.change(input(), { target: { value: 'abc' } })
    rerender({ pending: true })

    expect(input().readOnly).toBe(true)
    expect(button().disabled).toBe(true)
    expect(button().getAttribute('aria-busy')).toBe('true')
    expect(button().textContent).toContain('Searching…')
    fireEvent.submit(input().closest('form')!)
    expect(onSearch).not.toHaveBeenCalled()
  })

  it('shows a not-found message and marks the field invalid', () => {
    renderForm({ status: 'notFound' })
    const alert = screen.getByRole('alert')
    expect(alert.textContent).toContain('Thing not found.')
    // The alert is its own live region: no other wraps it, or it is announced twice.
    expect(alert.parentElement?.closest('[aria-live]')).toBeNull()
    expect(input().getAttribute('aria-invalid')).toBe('true')
  })

  it('reports edits, so the caller can clear a message', () => {
    const onChange = vi.fn()
    renderForm({ status: 'notFound', onChange })
    fireEvent.change(input(), { target: { value: 'abd' } })
    expect(onChange).toHaveBeenCalledTimes(1)
  })

  it('shows the error with a Try Again button', () => {
    const onRetry = vi.fn()
    renderForm({ status: 'error', onRetry })
    expect(screen.getByRole('alert').textContent).toContain("Couldn't look up the thing.")
    fireEvent.click(screen.getByRole('button', { name: 'Try Again' }))
    expect(onRetry).toHaveBeenCalledTimes(1)
  })

  it('shows the error without a button when there is no retry', () => {
    renderForm({ status: 'error' })
    expect(screen.getByRole('alert').textContent).toContain("Couldn't look up the thing.")
    expect(screen.queryByRole('button', { name: 'Try Again' })).toBeNull()
  })

  it("doesn't focus the field by default, and sets it in the app's sans font", () => {
    renderForm()
    expect(document.activeElement).not.toBe(input())
    expect(input().closest('.font-sans')).not.toBeNull()
  })

  it('focuses the field when asked', () => {
    render(
      <Theme>
        <LookupForm copy={COPY} onSearch={vi.fn()} autoFocus />
      </Theme>,
    )
    expect(document.activeElement).toBe(input())
  })

  it.each([
    ['mono', 'font-mono'],
    ['serif', 'font-serif'],
    ['sans', 'font-sans'],
  ] as const)('sets the field in the %s font', (font, className) => {
    render(
      <Theme>
        <LookupForm copy={COPY} onSearch={vi.fn()} font={font} />
      </Theme>,
    )
    expect(input().closest(`.${className}`)).not.toBeNull()
  })

  it('shows its footer below the form', () => {
    render(
      <Theme>
        <LookupForm copy={COPY} onSearch={vi.fn()} footer={<a href="/more">More</a>} />
      </Theme>,
    )
    const link = screen.getByRole('link', { name: 'More' })
    expect(link.closest('form')).toBeNull()
    expect(link.getAttribute('href')).toBe('/more')
  })

  it('shows no message while idle', () => {
    renderForm()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Try Again' })).toBeNull()
  })

  it('takes its fixed words from the labels the app set', () => {
    const onRetry = vi.fn()
    const labels = { ...defaultUiLabels, search: 'Find', searching: 'Finding…', tryAgain: 'Again' }
    const { rerender } = render(
      <Theme>
        <UiLabelsProvider labels={labels}>
          <LookupForm copy={COPY} onSearch={vi.fn()} status="error" onRetry={onRetry} />
        </UiLabelsProvider>
      </Theme>,
    )
    expect(screen.getByRole('button', { name: /Find/ })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Again' })).toBeTruthy()

    rerender(
      <Theme>
        <UiLabelsProvider labels={labels}>
          <LookupForm copy={COPY} onSearch={vi.fn()} pending />
        </UiLabelsProvider>
      </Theme>,
    )
    expect(screen.getByRole('button', { name: /Finding…/ })).toBeTruthy()
  })
})
