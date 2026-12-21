import type { JsonSchema, UISchemaElement } from '@jsonforms/core'
import type { ReactNode } from 'react'

export type FormPayload = {
  schema: JsonSchema
  uiSchema?: UISchemaElement
  data?: Record<string, unknown>
  readonly?: boolean
}

export type MarkdownPayload = {
  content: string
}

export type RedirectPayload = {
  checkout_url: string
  content: string
}

export type AlertVariant = 'info' | 'success' | 'warning' | 'error'

export type Alert = string | { message: string; title?: string; variant?: AlertVariant }

// Handle is one operation as the portal receives it: command identifies
// what to dispatch, label is the user-facing text, element is an identifier
// owned by this zone's renderer (e.g. 'primary_action', 'secondary_action'
// for a FORM zone). i18n holds label translations keyed by language
// code (e.g. 'fr', 'es'); see handleLabel in labels.tsx. Dispatch behavior — whether to
// gather form data, validation gating — is decided by the renderer based on
// element, not by any field on the handle itself. pre_confirm is the one
// exception: the task's artifacts can word the confirmation dialog for a
// handle, or skip it; see HandlePreConfirm.
export type Handle = {
  command: string
  label: string
  i18n?: Record<string, string>
  element?: string
  pre_confirm?: HandlePreConfirm
}

// The dialog that asks before a handle is sent. skip sends it without asking;
// a missing title or description leaves the portal's own text.
export type HandlePreConfirm = {
  skip?: boolean
  title?: string
  description?: string
}

// AutoFill returns a form's data with its fields filled in with sample values,
// for a demo.
export type AutoFill = (schema: JsonSchema, data: Record<string, unknown>) => Record<string, unknown>

// ZoneAction dispatches a handle a zone's renderer activated, with the data it
// gathered. draft is set when the renderer's element saves a draft of the step
// rather than completing it (a FORM zone's 'draft_action'); the caller then
// stores the data without moving the task on, and command is not sent.
export type ZoneAction = (
  command: string,
  data: Record<string, unknown>,
  options?: { draft?: boolean },
) => Promise<void>

// id is the section key from the task's render config. unique within a view.
type ZoneComponentBase = {
  id: string
  title?: string
  handles?: Handle[]
}

export type ZoneComponent =
  | (ZoneComponentBase & { type: 'FORM'; payload: FormPayload })
  | (ZoneComponentBase & { type: 'MARKDOWN'; payload: MarkdownPayload })
  | (ZoneComponentBase & { type: 'REDIRECT'; payload: RedirectPayload })

export type AuditEntry = {
  timestamp: string
  actor: string
  event: string
  from_state?: string
  to_state?: string
  details?: string
}

// ClaimHolder is the user holding a task's claim. name is their email for now, and
// empty if it could not be found. It carries no user id: use TaskClaim.mine.
export type ClaimHolder = {
  name: string
}

// TaskClaim is who holds the task's claim, as the caller sees it. mine is decided
// by the server: never compare ids or emails here.
export type TaskClaim = {
  holder?: ClaimHolder
  claimed_at?: string
  mine: boolean
}

// ZoneView is the wire shape served by GET /api/v1/tasks/{id}. There is
// no separate top-level actions list — operations ship inside their claiming
// zone's handles (joined to state legality by the backend assembler).
export type ZoneView = {
  task_id: string
  task_type: string
  // title names the task: its render config's title, else its task template's id.
  title?: string
  state: string
  // step_id is the step the task is on. A submission is posted to it, so one made
  // against a step the task has since left is rejected (409) instead of applied.
  step_id?: string
  // manifest_version is the artifact manifest version the task resolves its templates
  // through. Its forms load static data at this version.
  manifest_version: number
  alert?: Alert
  audit?: AuditEntry[]
  // claim is absent where the deployment does not use task claims.
  claim?: TaskClaim
  view: ZoneComponent[]
  created_at: string
  updated_at: string
}

export type ZoneRendererProps<T extends ZoneComponent['type']> = {
  payload: Extract<ZoneComponent, { type: T }>['payload']
}

export type ZoneRenderer<T extends ZoneComponent['type']> = (props: ZoneRendererProps<T>) => ReactNode
