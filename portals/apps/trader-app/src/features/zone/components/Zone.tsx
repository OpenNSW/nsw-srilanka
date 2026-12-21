import type { AutoFill, ZoneAction, ZoneComponent } from '@/features/zone/types'
import { isStepperUiSchema } from '@opennsw/jsonforms-renderers'
import { Surface } from '@opennsw/ui'
import { defaultRenderers, renderZoneComponent, type ZoneRenderers } from './renderers'

type Props = {
  component: ZoneComponent
  onAction?: ZoneAction
  autoFill?: AutoFill
  renderers?: ZoneRenderers
}

// Zone is the chrome around every rendered zone: section header (the zone's
// title, if available) + white rounded box. It is intentionally
// projector-agnostic — it forwards the dispatch callback verbatim and lets
// renderZoneComponent pick the renderer for the zone's type from renderers. A
// zone is interactive iff onAction is provided (and, for a FORM, the renderer
// finds legal handles on its component); that derivation lives in the
// renderers, not here.
export function Zone({ component, onAction, autoFill, renderers = defaultRenderers }: Props) {
  const content = renderZoneComponent(component, { onAction, autoFill }, renderers)
  return (
    <section className="space-y-2">
      {component.title && <h2 className="text-xs font-semibold text-foreground-muted">{component.title}</h2>}
      {/* A stepper form draws its own cards: the step list and the step. */}
      {component.type === 'FORM' && isStepperUiSchema(component.payload.uiSchema) ? (
        content
      ) : (
        <Surface>{content}</Surface>
      )}
    </section>
  )
}
