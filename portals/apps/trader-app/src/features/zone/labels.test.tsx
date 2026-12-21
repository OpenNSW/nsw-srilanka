import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { defaultTaskRendererLabels, handleLabel, useTaskRendererLabels, type TaskRendererI18n } from './labels'
import { TaskRendererLabelsProvider } from './TaskRendererLabelsProvider'
import type { Translator } from '@jsonforms/core'
import type { Handle } from './types'

function Probe() {
  const { labels, locale, translate } = useTaskRendererLabels()
  return <p>{`${labels.taskId}|${locale}|${translate('x', 'the default') ?? ''}`}</p>
}

describe('useTaskRendererLabels', () => {
  it('gives the English words, locale and default text without a provider', () => {
    render(<Probe />)
    expect(screen.getByText('Task ID|en|the default')).toBeTruthy()
  })

  it('gives what the provider holds', () => {
    render(
      <TaskRendererLabelsProvider
        labels={{ ...defaultTaskRendererLabels, taskId: 'Reference' }}
        locale="fr"
        translate={(id) => `translated ${id}`}
      >
        <Probe />
      </TaskRendererLabelsProvider>,
    )
    expect(screen.getByText('Reference|fr|translated x')).toBeTruthy()
  })

  it('keeps the default locale and text when the provider gives only words', () => {
    render(
      <TaskRendererLabelsProvider labels={{ ...defaultTaskRendererLabels, taskId: 'Reference' }}>
        <Probe />
      </TaskRendererLabelsProvider>,
    )
    expect(screen.getByText('Reference|en|the default')).toBeTruthy()
  })
})

describe('handleLabel', () => {
  const submit: Handle = { command: 'SUBMIT', label: 'Submit' }
  const i18n: TaskRendererI18n = {
    labels: { ...defaultTaskRendererLabels, handle: (h) => `app name for ${h.command}` },
    locale: 'fr',
    translate: ((_id: string, defaultMessage?: string) => defaultMessage) as Translator,
  }

  it('uses the handle’s own translation for the locale', () => {
    expect(handleLabel({ ...submit, i18n: { fr: 'Envoyer' } }, i18n)).toBe('Envoyer')
  })

  it('asks the app when the handle has no translation for the locale', () => {
    expect(handleLabel({ ...submit, i18n: { es: 'Enviar' } }, i18n)).toBe('app name for SUBMIT')
    expect(handleLabel(submit, i18n)).toBe('app name for SUBMIT')
  })

  it('asks the app when the handle’s translation is empty', () => {
    expect(handleLabel({ ...submit, i18n: { fr: '' } }, i18n)).toBe('app name for SUBMIT')
  })

  it('uses the handle’s label without an app name', () => {
    expect(handleLabel(submit, { ...i18n, labels: defaultTaskRendererLabels })).toBe('Submit')
  })
})
