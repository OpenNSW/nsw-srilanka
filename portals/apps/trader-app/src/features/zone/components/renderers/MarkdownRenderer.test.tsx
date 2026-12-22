import { fireEvent, render, screen } from '@testing-library/react'
import { Theme } from '@radix-ui/themes'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MarkdownRenderer } from './MarkdownRenderer'

function renderMarkdown(content: string) {
  render(
    <Theme>
      <MarkdownRenderer payload={{ content }} />
    </Theme>,
  )
}

describe('MarkdownRenderer', () => {
  const writeText = vi.fn().mockResolvedValue(undefined)

  beforeEach(() => {
    writeText.mockClear()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  })

  afterEach(() => {
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
  })

  it('shows a copy: link as code with a button that copies it', () => {
    renderMarkdown('- **Application Reference Number**: [`034/25236`](copy:)')

    expect(screen.getByText('034/25236').tagName).toBe('CODE')
    expect(screen.queryByRole('link')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Copy 034/25236' }))
    expect(writeText).toHaveBeenCalledWith('034/25236')
  })

  it('copies a copy: link’s value exactly as written in its code', () => {
    renderMarkdown('[`SO_12_A*`](copy:)')

    fireEvent.click(screen.getByRole('button', { name: 'Copy SO_12_A*' }))
    expect(writeText).toHaveBeenCalledWith('SO_12_A*')
  })

  it('copies the text of a copy: link written without code', () => {
    renderMarkdown('[**APP21F5FM6**](copy:)')

    expect(screen.getByText('APP21F5FM6').tagName).toBe('CODE')
    fireEvent.click(screen.getByRole('button', { name: 'Copy APP21F5FM6' }))
    expect(writeText).toHaveBeenCalledWith('APP21F5FM6')
  })

  it('shows code outside a copy: link with no button', () => {
    renderMarkdown('* **Amount Paid**: `5000.00`')

    expect(screen.getByText('5000.00').tagName).toBe('CODE')
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('gives each copy: link a button that copies its own value', () => {
    renderMarkdown('* **Application Number**: [`APP-1`](copy:)\n* **Permit Number**: [`PERMIT-2`](copy:)')

    fireEvent.click(screen.getByRole('button', { name: 'Copy PERMIT-2' }))
    fireEvent.click(screen.getByRole('button', { name: 'Copy APP-1' }))
    expect(writeText.mock.calls).toEqual([['PERMIT-2'], ['APP-1']])
  })

  it('copies a copy: link’s value without the spaces around it', () => {
    renderMarkdown('[ APP21F5FM6 ](copy:)')

    fireEvent.click(screen.getByRole('button', { name: 'Copy APP21F5FM6' }))
    expect(writeText).toHaveBeenCalledWith('APP21F5FM6')
  })

  it.each([
    ['no text', 'Reference: [](copy:)'],
    ['spaces', 'Reference: [   ](copy:)'],
    ['code of a space', 'Reference: [` `](copy:)'],
    ['an empty template value', 'Reference: [``](copy:)'],
  ])('shows nothing for a copy: link with %s', (_, content) => {
    const { container } = render(
      <Theme>
        <MarkdownRenderer payload={{ content }} />
      </Theme>,
    )

    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByRole('link')).toBeNull()
    expect(container.querySelector('code')).toBeNull()
    expect(container.textContent).not.toContain('`')
  })

  it('keeps a files: link a download link next to a copy: link', () => {
    renderMarkdown('* **Reference**: [`REF-9`](copy:) — [Download](files:svc:tok123)')

    expect(screen.getByRole('link', { name: 'Download' }).getAttribute('href')).toBe('files:svc:tok123')
    expect(screen.getByRole('button', { name: 'Copy REF-9' })).toBeTruthy()
  })

  it('treats a link to a bare storage key as any other link, not as a file', () => {
    renderMarkdown('[Download](2f8c1a4e-1b2c-4d3e-8f9a-0b1c2d3e4f5a.pdf)')

    const link = screen.getByRole('link', { name: 'Download' })
    expect(link.getAttribute('href')).toBe('2f8c1a4e-1b2c-4d3e-8f9a-0b1c2d3e4f5a.pdf')
    expect(link.getAttribute('target')).toBe('_blank')
  })

  it('shows a files: link with no file as its label', () => {
    renderMarkdown('[Download](files:)')

    expect(screen.getByText('Download')).toBeTruthy()
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('opens other links in a new tab', () => {
    renderMarkdown('[Payment portal](https://example.org/pay)')

    const link = screen.getByRole('link', { name: 'Payment portal' })
    expect(link.getAttribute('href')).toBe('https://example.org/pay')
    expect(link.getAttribute('target')).toBe('_blank')
  })
})
