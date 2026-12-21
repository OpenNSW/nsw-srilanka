import type { ReactNode } from 'react'
import type { AutoFill, ZoneAction, ZoneComponent } from '@/features/zone/types'
import { FormRenderer } from './FormRenderer'
import { MarkdownRenderer } from './MarkdownRenderer'
import { RedirectRenderer } from './RedirectRenderer'
import { UnknownRenderer } from './UnknownRenderer'

// RenderOptions carries the dispatch context for interactive renderers. A
// zone is interactive iff onAction is present: a FORM becomes editable, and a
// REDIRECT sends the browser to its checkout. MARKDOWN ignores the options; no
// type-specific branching lives in the caller. autoFill, when given, adds a
// demo auto-fill button to an editable FORM.
export type RenderOptions = {
  onAction?: ZoneAction
  autoFill?: AutoFill
}

// ZoneTypeRenderer draws a zone of one type, as the task view sends it.
export type ZoneTypeRenderer = (component: ZoneComponent, options: RenderOptions) => ReactNode

// ZoneRenderers maps a zone type to its renderer. An app adds a type, or
// replaces one, with { ...defaultRenderers, MY_TYPE: myRenderer }.
export type ZoneRenderers = Readonly<Partial<Record<string, ZoneTypeRenderer>>>

export const defaultRenderers: ZoneRenderers = {
  FORM: (component, { onAction, autoFill }) =>
    component.type === 'FORM' && (
      <FormRenderer payload={component.payload} handles={component.handles} onAction={onAction} autoFill={autoFill} />
    ),
  MARKDOWN: (component) => component.type === 'MARKDOWN' && <MarkdownRenderer payload={component.payload} />,
  REDIRECT: (component, { onAction }) =>
    component.type === 'REDIRECT' && (
      <RedirectRenderer
        key={component.payload.checkout_url}
        payload={component.payload}
        interactive={onAction !== undefined}
      />
    ),
}

// renderZoneComponent draws a zone with its type's renderer, and names a type
// that has none.
export function renderZoneComponent(
  component: ZoneComponent,
  options: RenderOptions = {},
  renderers: ZoneRenderers = defaultRenderers,
) {
  const render = renderers[component.type]
  return render ? render(component, options) : <UnknownRenderer type={component.type} />
}
