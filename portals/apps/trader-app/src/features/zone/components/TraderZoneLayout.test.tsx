import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Theme } from '@radix-ui/themes'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SearchServiceRegistry } from '@opennsw/jsonforms-renderers'
import '@/i18n'
import type { UserManager } from 'oidc-client-ts'
import { configureHttp, http } from '@portals/platform'
import type { ZoneView } from '@/features/zone/types'
import { TraderZoneLayout } from './TraderZoneLayout'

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

function task(manifestVersion: number): ZoneView {
  return {
    task_id: 't-1',
    task_type: 'APPLICATION',
    state: 'PENDING_USER',
    manifest_version: manifestVersion,
    view: [{ id: 'note', type: 'MARKDOWN', payload: { content: 'Hello' } }],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  }
}

beforeEach(() => {
  provided.length = 0
  configureHttp({ userManager: {} as UserManager, baseUrl: 'http://api.test' })
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: { data: [] } })
})

describe('TraderZoneLayout', () => {
  it("gives the task's forms static data at the task's manifest version", async () => {
    render(
      <Theme>
        <TraderZoneLayout task={task(6)} />
      </Theme>,
    )

    const services = provided.at(-1)
    expect(services).toBeDefined()
    await services!['static-data'].search({
      query: '',
      signal: new AbortController().signal,
      params: { id: 'layout-ports', version: '1' },
    })
    expect(mockRequest).toHaveBeenCalledWith(expect.objectContaining({ params: { manifestVersion: 6 } }))
  })

  describe("when a refetch finds the task's form", () => {
    function formTask(stepId: string, name: string): ZoneView {
      return {
        ...task(1),
        step_id: stepId,
        view: [
          {
            id: 'form',
            type: 'FORM',
            payload: {
              schema: { type: 'object', properties: { name: { type: 'string', title: 'Name' } } },
              uiSchema: { type: 'VerticalLayout', elements: [{ type: 'Control', scope: '#/properties/name' }] },
              data: { name },
            },
          },
        ] as ZoneView['view'],
      }
    }

    function renderTask(t: ZoneView) {
      const { rerender } = render(
        <Theme>
          <TraderZoneLayout task={t} />
        </Theme>,
      )
      return (next: ZoneView) =>
        rerender(
          <Theme>
            <TraderZoneLayout task={next} />
          </Theme>,
        )
    }

    const nameField = () => screen.getByRole<HTMLInputElement>('textbox')
    const settle = () => act(() => new Promise((resolve) => setTimeout(resolve, 100)))

    // JsonForms reports the form's data a moment after mount and after each
    // edit, so the edit waits for the first report and then for its own.
    async function typeName(value: string) {
      await settle()
      fireEvent.change(nameField(), { target: { value } })
      await settle()
    }

    it('on another step, shows that step’s data rather than input typed on the last one', async () => {
      const refetch = renderTask(formTask('step-1', 'Tea'))
      await typeName('Coffee')

      refetch(formTask('step-2', 'Milk'))

      await waitFor(() => expect(nameField().value).toBe('Milk'))
    })

    it('on the same step, keeps the input', async () => {
      const refetch = renderTask(formTask('step-1', 'Tea'))
      await typeName('Coffee')

      refetch(formTask('step-1', 'Tea'))

      await waitFor(() => expect(nameField().value).toBe('Coffee'))
    })
  })
})
