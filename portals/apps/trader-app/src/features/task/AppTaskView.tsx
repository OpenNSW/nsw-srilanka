import { useMemo, type ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { StatusBadge } from '@opennsw/ui'
import { getBooleanEnv, humanizeStatus } from '@portals/platform'
import { TaskView } from '@/features/zone/components/TaskView'
import { workflowStatusI18nKey, workflowStatusTone } from '@/features/consignment/workflowStatus'
import { TranslatedTaskLabels } from '@/components/TranslatedTaskLabels'
import { taskSearchServices } from '@/services/searchService'
import { autoFillForm } from '@/utils/formUtils'

type Props = Pick<ComponentProps<typeof TaskView>, 'task' | 'onSubmitForm' | 'formEpoch' | 'title'>

// AppTaskView is TaskView with this app's parts: its words, the status badge,
// the search services at the task's manifest version, and the demo auto-fill
// when SHOW_AUTOFILL_BUTTON is set.
export function AppTaskView({ task, title, ...props }: Props) {
  const { t } = useTranslation()
  // The task's forms load static data as the task's own manifest lists it.
  const searchServices = useMemo(() => taskSearchServices(task.manifest_version), [task.manifest_version])
  const renderStatus = (state: string) => {
    const statusKey = workflowStatusI18nKey(state)
    return (
      <StatusBadge tone={workflowStatusTone(state)} size="2">
        {statusKey ? t(statusKey) : humanizeStatus(state)}
      </StatusBadge>
    )
  }
  return (
    <TranslatedTaskLabels>
      <TaskView
        {...props}
        task={task}
        title={title || task.title || humanizeStatus(task.task_type)}
        searchServices={searchServices}
        renderStatus={renderStatus}
        autoFill={getBooleanEnv('SHOW_AUTOFILL_BUTTON', false) ? autoFillForm : undefined}
      />
    </TranslatedTaskLabels>
  )
}
