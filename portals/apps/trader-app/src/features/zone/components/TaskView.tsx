import type { Alert, AlertVariant, AuditEntry, AutoFill, ZoneAction, ZoneView } from '@/features/zone/types'
import type { ReactNode } from 'react'
import { SearchServiceProvider, type SearchServiceRegistry } from '@opennsw/jsonforms-renderers'
import { Zone } from './Zone'
import type { ZoneRenderers } from './renderers'
import { zoneWidthClass } from '@/features/zone/width'
import { useTaskRendererLabels, type TaskRendererLabels } from '@/features/zone/labels'
import { Banner, CopyableId, Surface } from '@opennsw/ui'

type Props = {
  task: ZoneView
  onSubmitForm?: ZoneAction
  // Changes once an action's refetch has landed. Part of each zone's key, so a
  // step returning to the same form remounts it against the refreshed data
  // rather than leaving the values it mounted with on screen. The key also
  // holds the step, so a refetch that finds the task on another step mounts
  // that step's form afresh instead of keeping the last step's input in it.
  formEpoch?: number
  // The task's name. Without one the title is the task view's own title, or
  // else its task type.
  title?: string
  // The search services the task's forms use for their x-search fields.
  searchServices?: SearchServiceRegistry
  // Draws the task's state beside its title. Without it no state shows.
  renderStatus?: (state: string) => ReactNode
  // The renderer for each zone type. Without it the defaults draw FORM,
  // MARKDOWN and REDIRECT zones.
  renderers?: ZoneRenderers
  // Adds a demo auto-fill button to the task's editable forms.
  autoFill?: AutoFill
}

// TaskView draws a task as OpenNSW/core's task view describes it: a header,
// the task's alert, its zones and its activity. It calls no API: the task
// comes in, and the user's actions go out through onSubmitForm.
export function TaskView({
  task,
  onSubmitForm,
  formEpoch = 0,
  title,
  searchServices,
  renderStatus,
  renderers,
  autoFill,
}: Props) {
  const { labels } = useTaskRendererLabels()
  const alert: Alert | undefined =
    task.alert ?? (task.state === 'ON_HOLD' ? { variant: 'warning', message: labels.onHold } : undefined)
  const zones = task.view.map((component) => (
    <Zone
      key={`${component.id}:${task.task_id}:${task.step_id}:${task.state}:${formEpoch}`}
      component={component}
      onAction={onSubmitForm}
      autoFill={autoFill}
      renderers={renderers}
    />
  ))
  return (
    <div className={`${zoneWidthClass(task)} mx-auto px-4 sm:px-6 lg:px-8 py-10 space-y-8`}>
      <Header task={task} title={title} renderStatus={renderStatus} />
      {alert !== undefined && <AlertBanner alert={alert} />}
      {searchServices ? <SearchServiceProvider services={searchServices}>{zones}</SearchServiceProvider> : zones}
      {task.audit && task.audit.length > 0 && <AuditLog entries={task.audit} />}
    </div>
  )
}

function AlertBanner({ alert }: { alert: Alert }) {
  const { title, message, variant } = normaliseAlert(alert)
  return (
    <Banner variant={variant} title={title}>
      {message}
    </Banner>
  )
}

function normaliseAlert(alert: Alert): { message: string; title?: string; variant: AlertVariant } {
  if (typeof alert === 'string') return { message: alert, variant: 'info' }
  return { message: alert.message, title: alert.title, variant: alert.variant ?? 'info' }
}

function AuditLog({ entries }: { entries: AuditEntry[] }) {
  const { labels } = useTaskRendererLabels()
  const sorted = [...entries].sort((a, b) => b.timestamp.localeCompare(a.timestamp))
  return (
    <Surface as="details" elevation="sm" className="group overflow-hidden">
      <summary className="cursor-pointer list-none px-4 py-3 flex items-center justify-between gap-2 hover:bg-app-bg">
        <span className="flex items-center gap-2">
          <svg
            className="w-4 h-4 text-foreground-muted transition-transform group-open:rotate-90"
            viewBox="0 0 20 20"
            fill="currentColor"
          >
            <path
              fillRule="evenodd"
              d="M7.21 14.77a.75.75 0 01.02-1.06L11.168 10 7.23 6.29a.75.75 0 111.04-1.08l4.5 4.25a.75.75 0 010 1.08l-4.5 4.25a.75.75 0 01-1.06-.02z"
              clipRule="evenodd"
            />
          </svg>
          <span className="text-sm font-semibold text-foreground-muted">{labels.audit.title}</span>
          <span className="text-xs text-foreground-muted">{labels.audit.entries(entries.length)}</span>
        </span>
      </summary>
      <div className="relative border-t border-border/60 px-4 py-4">
        <div className="absolute left-6.5 top-6 bottom-6 w-px bg-app-surface-muted" aria-hidden />
        <ol className="space-y-4">
          {sorted.map((entry) => (
            <AuditEntryRow key={`${entry.timestamp}:${entry.event}`} entry={entry} />
          ))}
        </ol>
      </div>
    </Surface>
  )
}

function AuditEntryRow({ entry }: { entry: AuditEntry }) {
  const { labels } = useTaskRendererLabels()
  const color = auditDotColor(entry)
  return (
    <li className="relative flex items-start gap-3">
      <span
        className={`relative z-10 mt-1 inline-block w-2.5 h-2.5 rounded-full ring-4 ring-app-surface ${color}`}
        aria-hidden
      />
      <div className="flex-1 min-w-0">
        <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
          <p className="text-sm text-foreground">
            <span className="font-semibold">{entry.actor}</span>{' '}
            <span className="text-foreground-muted">{entry.event}</span>
            {entry.from_state && entry.to_state && (
              <span className="ml-2 text-xs text-foreground-muted font-mono">
                {entry.from_state} → {entry.to_state}
              </span>
            )}
          </p>
          <time className="text-xs text-foreground-muted shrink-0" dateTime={entry.timestamp}>
            {formatRelative(entry.timestamp, labels.audit)}
          </time>
        </div>
        {entry.details && <p className="mt-1 text-sm text-foreground-muted whitespace-pre-wrap">{entry.details}</p>}
      </div>
    </li>
  )
}

function auditDotColor(entry: AuditEntry): string {
  const text = entry.event.toLowerCase()
  if (text.includes('submit')) return 'bg-success'
  if (text.includes('reject') || text.includes('fail')) return 'bg-error'
  if (text.includes('feedback') || text.includes('clarif') || text.includes('request')) return 'bg-warning'
  if (text.includes('approv')) return 'bg-success'
  return 'bg-foreground-muted'
}

function formatRelative(iso: string, audit: TaskRendererLabels['audit']): string {
  const ts = new Date(iso).getTime()
  if (Number.isNaN(ts)) return iso
  const diff = Date.now() - ts
  const mins = Math.floor(diff / 60000)
  if (mins < 1) return audit.justNow
  if (mins < 60) return audit.minutesAgo(mins)
  const hours = Math.floor(mins / 60)
  if (hours < 24) return audit.hoursAgo(hours)
  const days = Math.floor(mins / 60 / 24)
  if (days < 7) return audit.daysAgo(days)
  return new Date(iso).toLocaleDateString()
}

function Header({
  task,
  title,
  renderStatus,
}: {
  task: ZoneView
  title?: string
  renderStatus?: (state: string) => ReactNode
}) {
  const { labels } = useTaskRendererLabels()
  return (
    <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
      <div className="min-w-0">
        <h1 className="text-2xl sm:text-3xl font-semibold tracking-tight text-foreground">
          {title || task.title || task.task_type}
        </h1>
        <p className="mt-1">
          <CopyableId label={labels.taskId} id={task.task_id} />
        </p>
      </div>
      {renderStatus && <span className="shrink-0">{renderStatus(task.state)}</span>}
    </div>
  )
}
