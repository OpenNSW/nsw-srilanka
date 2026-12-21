import type { ZoneRendererProps } from '@/features/zone/types'
import { Markdown } from './Markdown'

export function MarkdownRenderer({ payload }: ZoneRendererProps<'MARKDOWN'>) {
  return (
    <div className="p-4 sm:p-6 text-sm text-foreground-muted leading-relaxed space-y-3">
      <Markdown content={payload.content} />
    </div>
  )
}
