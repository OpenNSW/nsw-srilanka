import { ROUTES } from '@/constants'

// The location state a screen sets when it opens the debugger, so the debugger's back button
// returns there.
export interface DebuggerOrigin {
  from: 'dashboard'
}

export const FROM_DASHBOARD: DebuggerOrigin = { from: 'dashboard' }

export interface DebuggerBack {
  to: string
  label: string
}

// Where the debugger's back button goes, given the location state it was opened with: the
// dashboard when it was opened from there, else the search, which is also where a pasted or
// reloaded link (which has no state) goes.
export function debuggerBack(state: unknown): DebuggerBack {
  if ((state as Partial<DebuggerOrigin> | null)?.from === 'dashboard') {
    return { to: ROUTES.ADMIN, label: 'Back to dashboard' }
  }
  return { to: ROUTES.ADMIN_SEARCH, label: 'Back to search' }
}
