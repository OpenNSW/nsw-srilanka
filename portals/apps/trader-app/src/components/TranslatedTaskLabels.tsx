import { useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { Translator } from '@jsonforms/core'
import { defaultTaskRendererLabels, type TaskRendererLabels } from '@/features/zone/labels'
import { TaskRendererLabelsProvider } from '@/features/zone/TaskRendererLabelsProvider'
import { translatedHandleLabel } from '@/features/task/handleLabels'

// Gives the task renderer its words, and its forms their text, in the current
// language.
export function TranslatedTaskLabels({ children }: { children: ReactNode }) {
  const { t, i18n } = useTranslation()
  const labels = useMemo<TaskRendererLabels>(
    () => ({
      taskId: t('tasks.taskId'),
      onHold: t('tasks.onHoldBanner'),
      audit: {
        title: t('audit.title'),
        entries: (count) => t('audit.entries', { count }),
        justNow: t('audit.time.justNow'),
        minutesAgo: (mins) => t('audit.time.minutesAgo', { mins }),
        hoursAgo: (hours) => t('audit.time.hoursAgo', { hours }),
        daysAgo: (days) => t('audit.time.daysAgo', { days }),
      },
      form: {
        requiredFields: t('tasks.validation.requiredFields'),
        draftSaved: t('tasks.draftSaved'),
        checking: t('tasks.checking'),
        savingDraft: t('tasks.savingDraft'),
        submitting: t('tasks.submitting'),
        // The demo button has no translation.
        autoFill: defaultTaskRendererLabels.form.autoFill,
        confirmTitle: (action) => t('tasks.confirm.title', { action }),
        confirmDescription: t('tasks.confirm.description'),
        confirmCancel: t('tasks.confirm.cancel'),
      },
      redirect: {
        redirecting: t('tasks.redirect.redirecting'),
        redirectedTitle: t('tasks.redirect.redirectedTitle'),
        redirectedDescription: t('tasks.redirect.redirectedDescription'),
        returnToPayment: t('tasks.redirect.returnToPayment'),
        resetRedirection: t('tasks.redirect.resetRedirection'),
      },
      handle: (handle) => translatedHandleLabel(handle, t),
    }),
    [t],
  )
  // A form's own text: its form.<id> key, then the id as a key of its own,
  // and otherwise the form's default.
  const translate = useMemo(
    () =>
      ((id: string, defaultMessage?: string, values?: Record<string, unknown>) => {
        const formKey = `form.${id}`
        if (i18n.exists(formKey)) {
          return String(t(formKey as never, values ?? {}))
        }
        if (i18n.exists(id)) {
          return String(t(id as never, values ?? {}))
        }
        return defaultMessage
      }) as Translator,
    [i18n, t],
  )
  return (
    <TaskRendererLabelsProvider labels={labels} locale={i18n.resolvedLanguage ?? i18n.language} translate={translate}>
      {children}
    </TaskRendererLabelsProvider>
  )
}
