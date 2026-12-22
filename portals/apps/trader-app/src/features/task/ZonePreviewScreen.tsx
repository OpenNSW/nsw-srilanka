import { AppTaskView } from './AppTaskView'
import { SAMPLE_TASK } from '@/features/zone/fixtures'

export function ZonePreviewScreen() {
  return (
    <div className="min-h-screen bg-app-bg pb-16 lg:pb-8">
      <AppTaskView task={SAMPLE_TASK} />
    </div>
  )
}
