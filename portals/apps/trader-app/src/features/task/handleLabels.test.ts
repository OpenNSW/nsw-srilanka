import type { TFunction } from 'i18next'
import { describe, expect, it } from 'vitest'
import { translatedHandleLabel } from './handleLabels'

// Shows which key was asked for.
const t = ((key: string) => `T(${key})`) as unknown as TFunction
// Has no translation for anything.
const blankT = (() => '') as unknown as TFunction

describe('translatedHandleLabel', () => {
  it('translates a label it knows', () => {
    expect(translatedHandleLabel({ command: 'SUBMIT', label: 'Submit Application' }, t)).toBe(
      'T(tasks.handles.submitApplication)',
    )
  })

  it('trims the label before it looks it up', () => {
    expect(translatedHandleLabel({ command: 'SUBMIT', label: '  Submit ' }, t)).toBe('T(tasks.handles.submit)')
  })

  it('names a draft action it doesn’t know as a draft', () => {
    expect(translatedHandleLabel({ command: 'KEEP', label: 'Keep for later', element: 'draft_action' }, t)).toBe(
      'T(tasks.handles.saveAsDraft)',
    )
  })

  it('keeps a label it doesn’t know', () => {
    expect(translatedHandleLabel({ command: 'NOTIFY', label: 'Approve and Notify' }, t)).toBe('Approve and Notify')
  })

  it('keeps the label when the translation is empty', () => {
    expect(translatedHandleLabel({ command: 'SUBMIT', label: 'Submit', element: 'draft_action' }, blankT)).toBe(
      'Submit',
    )
  })
})
