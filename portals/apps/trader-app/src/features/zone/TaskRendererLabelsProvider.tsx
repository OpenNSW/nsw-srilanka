import type { Translator } from '@jsonforms/core'
import { useMemo, type ReactNode } from 'react'
import { defaultTaskRendererI18n, TaskRendererI18nContext, type TaskRendererLabels } from '@/features/zone/labels'

// Gives the task renderer inside it its words, and its forms a locale and a
// translate for their own text.
export function TaskRendererLabelsProvider({
  labels,
  locale = defaultTaskRendererI18n.locale,
  translate = defaultTaskRendererI18n.translate,
  children,
}: {
  labels: TaskRendererLabels
  locale?: string
  translate?: Translator
  children: ReactNode
}) {
  const value = useMemo(() => ({ labels, locale, translate }), [labels, locale, translate])
  return <TaskRendererI18nContext value={value}>{children}</TaskRendererI18nContext>
}
