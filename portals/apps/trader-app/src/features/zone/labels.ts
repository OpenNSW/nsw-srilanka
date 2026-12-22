import type { Translator } from '@jsonforms/core'
import { createContext, useContext } from 'react'
import type { Handle } from '@/features/zone/types'

// The task renderer's words. An app gives them in its own language through
// TaskRendererLabelsProvider.
export interface TaskRendererLabels {
  taskId: string
  // The alert a task on hold shows when it has no alert of its own.
  onHold: string
  audit: {
    title: string
    entries: (count: number) => string
    justNow: string
    minutesAgo: (minutes: number) => string
    hoursAgo: (hours: number) => string
    daysAgo: (days: number) => string
  }
  form: {
    requiredFields: string
    draftSaved: string
    checking: string
    savingDraft: string
    submitting: string
    autoFill: string
    confirmTitle: (action: string) => string
    confirmDescription: string
    confirmCancel: string
  }
  redirect: {
    redirecting: string
    redirectedTitle: string
    redirectedDescription: string
    returnToPayment: string
    resetRedirection: string
  }
  // The name of a handle whose own translations (Handle.i18n) have none for
  // the locale.
  handle: (handle: Handle) => string
}

// English, for an app that sets no provider, and for tests.
export const defaultTaskRendererLabels: TaskRendererLabels = {
  taskId: 'Task ID',
  onHold: 'This step is on hold while our team looks into a problem. No action is needed from you.',
  audit: {
    title: 'Activity',
    entries: (count) => `· ${count} entries`,
    justNow: 'just now',
    minutesAgo: (minutes) => `${minutes}m ago`,
    hoursAgo: (hours) => `${hours}h ago`,
    daysAgo: (days) => `${days}d ago`,
  },
  form: {
    requiredFields: 'Please fill in all required fields.',
    draftSaved: 'Draft saved',
    checking: 'Checking…',
    savingDraft: 'Saving…',
    submitting: 'Submitting...',
    autoFill: 'Demo - Auto Fill',
    confirmTitle: (action) => `${action}?`,
    confirmDescription: 'Once confirmed, this action cannot be changed or undone. Please review before you continue.',
    confirmCancel: 'Go back',
  },
  redirect: {
    redirecting: 'Redirecting to payment gateway…',
    redirectedTitle: 'Redirected to Payment Gateway',
    redirectedDescription: 'Your session was redirected to the external payment gateway.',
    returnToPayment: 'Return to payment session',
    resetRedirection: 'Reset redirection state',
  },
  handle: (handle) => handle.label,
}

// The renderer's language: its words, and for its forms the locale and a
// translate for the forms' own text, as JSON Forms asks for them.
export interface TaskRendererI18n {
  labels: TaskRendererLabels
  locale: string
  translate: Translator
}

export const defaultTaskRendererI18n: TaskRendererI18n = {
  labels: defaultTaskRendererLabels,
  locale: 'en',
  translate: ((_id: string, defaultMessage?: string) => defaultMessage) as Translator,
}

// Holds what TaskRendererLabelsProvider gives; the English defaults without it.
export const TaskRendererI18nContext = createContext<TaskRendererI18n>(defaultTaskRendererI18n)

export function useTaskRendererLabels(): TaskRendererI18n {
  return useContext(TaskRendererI18nContext)
}

// handleLabel names a handle: its own translation for the locale when the
// task's artifacts give one, and otherwise the app's name for it.
export function handleLabel(handle: Handle, { labels, locale }: TaskRendererI18n): string {
  return handle.i18n?.[locale] || labels.handle(handle)
}
