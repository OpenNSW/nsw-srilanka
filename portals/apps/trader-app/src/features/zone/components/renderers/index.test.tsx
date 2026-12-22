import { render, screen } from '@testing-library/react'
import { Theme } from '@radix-ui/themes'
import { describe, expect, it } from 'vitest'
import type { ZoneComponent } from '@/features/zone/types'
import { defaultRenderers, renderZoneComponent, type RenderOptions, type ZoneRenderers } from './index'

const markdown: ZoneComponent = { id: 'note', type: 'MARKDOWN', payload: { content: 'Hello' } }
// A zone of a type the defaults don't know, as a task view could send it.
const chart = { id: 'chart', type: 'CHART', payload: {} } as unknown as ZoneComponent

function renderZone(component: ZoneComponent, options?: RenderOptions, renderers?: ZoneRenderers) {
  return render(<Theme>{renderZoneComponent(component, options, renderers)}</Theme>)
}

describe('renderZoneComponent', () => {
  it('draws a zone with the default renderer for its type', () => {
    renderZone(markdown)
    expect(screen.getByText('Hello')).toBeTruthy()
  })

  it('draws a type the app adds', () => {
    renderZone(chart, {}, { ...defaultRenderers, CHART: (component) => <p>chart {component.id}</p> })
    expect(screen.getByText('chart chart')).toBeTruthy()
  })

  it('draws a type with the renderer the app puts in place of the default', () => {
    renderZone(markdown, {}, { ...defaultRenderers, MARKDOWN: () => <p>the app’s markdown</p> })
    expect(screen.getByText('the app’s markdown')).toBeTruthy()
    expect(screen.queryByText('Hello')).toBeNull()
  })

  it('gives the renderer the options', () => {
    const onAction = () => Promise.resolve()
    renderZone(
      chart,
      { onAction },
      { CHART: (_component, options) => <p>{options.onAction ? 'editable' : 'read-only'}</p> },
    )
    expect(screen.getByText('editable')).toBeTruthy()
  })

  it('names a type that has no renderer', () => {
    renderZone(chart)
    expect(screen.getByText('No renderer for component type: CHART')).toBeTruthy()
  })
})
