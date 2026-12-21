import { act, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import i18n from '@/i18n'
import { useTaskRendererLabels } from '@/features/zone/labels'
import { TranslatedTaskLabels } from './TranslatedTaskLabels'

function Probe({ formId }: { formId: string }) {
  const { labels, locale, translate } = useTaskRendererLabels()
  return (
    <ul>
      <li>{labels.taskId}</li>
      <li>{labels.audit.minutesAgo(5)}</li>
      <li>{labels.form.confirmTitle('Send it')}</li>
      <li>{labels.form.autoFill}</li>
      <li>handle: {labels.handle({ command: 'SUBMIT', label: 'Submit Application' })}</li>
      <li>locale: {locale}</li>
      <li>form: {translate(formId, 'the form’s default')}</li>
    </ul>
  )
}

function renderProbe(formId = 'unknown.field') {
  return render(
    <TranslatedTaskLabels>
      <Probe formId={formId} />
    </TranslatedTaskLabels>,
  )
}

afterEach(async () => {
  await act(() => i18n.changeLanguage('en'))
})

describe('TranslatedTaskLabels', () => {
  it('gives the task renderer the app’s words', () => {
    renderProbe()
    expect(screen.getByText('Task ID')).toBeTruthy()
    expect(screen.getByText('5m ago')).toBeTruthy()
    expect(screen.getByText('Send it?')).toBeTruthy()
    expect(screen.getByText('Demo - Auto Fill')).toBeTruthy()
    expect(screen.getByText('handle: Submit Application')).toBeTruthy()
    expect(screen.getByText('locale: en')).toBeTruthy()
  })

  it('gives a form its form.<id> text, then the id’s own, then the form’s default', () => {
    i18n.addResource('en', 'translation', 'form.probe.field', 'The form text')
    i18n.addResource('en', 'translation', 'probe.field', 'The id text')
    const { unmount } = renderProbe('probe.field')
    expect(screen.getByText('form: The form text')).toBeTruthy()
    unmount()

    i18n.addResource('en', 'translation', 'probe.other', 'The id text')
    const second = renderProbe('probe.other')
    expect(screen.getByText('form: The id text')).toBeTruthy()
    second.unmount()

    renderProbe('probe.none')
    expect(screen.getByText('form: the form’s default')).toBeTruthy()
  })

  it('follows a change of language', async () => {
    renderProbe()
    await act(() => i18n.changeLanguage('si'))
    expect(screen.getByText('locale: si')).toBeTruthy()
    expect(screen.queryByText('Task ID')).toBeNull()
  })
})
