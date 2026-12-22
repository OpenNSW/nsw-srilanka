import { render, screen } from '@testing-library/react'
import { Theme } from '@radix-ui/themes'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SearchServiceRegistry } from '@opennsw/jsonforms-renderers'
import '@/i18n'
import type { UserManager } from 'oidc-client-ts'
import { configureHttp, http } from '@portals/platform'
import type { ZoneView } from '@/features/zone/types'
import { AppTaskView } from './AppTaskView'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

// Records the registry each SearchServiceProvider is given, then renders its children as the
// real one would.
const provided = vi.hoisted(() => [] as SearchServiceRegistry[])
vi.mock('@opennsw/jsonforms-renderers', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@opennsw/jsonforms-renderers')>()
  return {
    ...actual,
    SearchServiceProvider: (props: { services: SearchServiceRegistry; children: ReactNode }) => {
      provided.push(props.services)
      return <actual.SearchServiceProvider {...props} />
    },
  }
})

const mockRequest = vi.spyOn(http, 'request')

function task(overrides: Partial<ZoneView> = {}): ZoneView {
  return {
    task_id: 't-1',
    task_type: 'APPLICATION',
    state: 'PENDING_USER',
    manifest_version: 6,
    view: [{ id: 'note', type: 'MARKDOWN', payload: { content: 'Hello' } }],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

const formView = [
  {
    id: 'form',
    type: 'FORM',
    handles: [{ command: 'SUBMIT', label: 'Submit', element: 'primary_action' }],
    payload: {
      schema: { type: 'object', properties: { name: { type: 'string', title: 'Name' } } },
      uiSchema: { type: 'VerticalLayout', elements: [{ type: 'Control', scope: '#/properties/name' }] },
    },
  },
] as ZoneView['view']

function renderAppTaskView(props: Parameters<typeof AppTaskView>[0]) {
  return render(
    <Theme>
      <AppTaskView {...props} />
    </Theme>,
  )
}

beforeEach(() => {
  provided.length = 0
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
  configureHttp({ userManager: {} as UserManager, baseUrl: 'http://api.test' })
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: { data: [] } })
})

describe('AppTaskView', () => {
  it("gives the task's forms static data at the task's manifest version", async () => {
    renderAppTaskView({ task: task() })

    const services = provided.at(-1)
    expect(services).toBeDefined()
    await services!['static-data'].search({
      query: '',
      signal: new AbortController().signal,
      params: { id: 'layout-list', version: '1' },
    })
    expect(mockRequest).toHaveBeenCalledWith(expect.objectContaining({ params: { manifestVersion: 6 } }))
  })

  it('names a known state with its translation, and any other state in title case', () => {
    const { rerender } = renderAppTaskView({ task: task({ state: 'PENDING_USER' }) })
    expect(screen.getByText('In Progress')).toBeTruthy()

    rerender(
      <Theme>
        <AppTaskView task={task({ state: 'AWAITING_REVIEW' })} />
      </Theme>,
    )
    expect(screen.getByText('Awaiting Review')).toBeTruthy()
  })

  it('names an untitled task by its task type in title case', () => {
    renderAppTaskView({ task: task() })
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Application')
  })

  it('offers the demo auto-fill only when SHOW_AUTOFILL_BUTTON is set', () => {
    const onSubmitForm = vi.fn(() => Promise.resolve())
    const { unmount } = renderAppTaskView({ task: task({ view: formView }), onSubmitForm })
    expect(screen.queryByRole('button', { name: 'Demo - Auto Fill' })).toBeNull()
    unmount()

    window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test', SHOW_AUTOFILL_BUTTON: 'true' }
    renderAppTaskView({ task: task({ view: formView }), onSubmitForm })
    expect(screen.getByRole('button', { name: 'Demo - Auto Fill' })).toBeTruthy()
  })

  it('shows its words in the app’s language', () => {
    renderAppTaskView({ task: task() })
    expect(screen.getByText('Task ID')).toBeTruthy()
  })
})
