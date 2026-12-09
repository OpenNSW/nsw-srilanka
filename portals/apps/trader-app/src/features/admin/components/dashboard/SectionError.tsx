import { Button, Callout } from '@radix-ui/themes'
import { ExclamationTriangleIcon, ReloadIcon } from '@radix-ui/react-icons'

// A dashboard section that failed to load, in place of its content. Each section has its own, so
// one failing leaves the others on screen.
export function SectionError({ onRetry, className }: { onRetry: () => void; className?: string }) {
  return (
    <Callout.Root color="red" role="alert" className={className}>
      <Callout.Icon>
        <ExclamationTriangleIcon />
      </Callout.Icon>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Callout.Text>Couldn't load this section.</Callout.Text>
        <Button type="button" variant="outline" color="gray" size="1" onClick={onRetry}>
          <ReloadIcon />
          Retry
        </Button>
      </div>
    </Callout.Root>
  )
}
