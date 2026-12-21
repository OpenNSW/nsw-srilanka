import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Theme } from '@radix-ui/themes'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SearchServiceRegistry } from '@opennsw/jsonforms-renderers'
import type { ZoneView } from '@/features/zone/types'
import { defaultTaskRendererLabels } from '@/features/zone/labels'
import { TaskRendererLabelsProvider } from '@/features/zone/TaskRendererLabelsProvider'
import { TaskView } from './TaskView'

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

function task(overrides: Partial<ZoneView> = {}): ZoneView {
  return {
    task_id: 't-1',
    task_type: 'APPLICATION',
    state: 'PENDING_USER',
    manifest_version: 1,
    view: [{ id: 'note', type: 'MARKDOWN', payload: { content: 'Hello' } }],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function formTask(overrides: Partial<ZoneView> = {}): ZoneView {
  return task({
    view: [
      {
        id: 'form',
        type: 'FORM',
        handles: [{ command: 'SUBMIT', label: 'Submit', element: 'primary_action' }],
        payload: {
          schema: { type: 'object', properties: { name: { type: 'string', title: 'Name' } } },
          uiSchema: { type: 'VerticalLayout', elements: [{ type: 'Control', scope: '#/properties/name' }] },
        },
      },
    ] as ZoneView['view'],
    ...overrides,
  })
}

function renderTaskView(props: Parameters<typeof TaskView>[0]) {
  return render(
    <Theme>
      <TaskView {...props} />
    </Theme>,
  )
}

beforeEach(() => {
  provided.length = 0
})

describe('TaskView', () => {
  it('names the task by its title, else the task view’s title, else its task type', () => {
    const { rerender } = renderTaskView({ task: task({ title: 'From the view' }), title: 'From the app' })
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('From the app')

    rerender(
      <Theme>
        <TaskView task={task({ title: 'From the view' })} />
      </Theme>,
    )
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('From the view')

    rerender(
      <Theme>
        <TaskView task={task()} />
      </Theme>,
    )
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('APPLICATION')
  })

  it('draws the task’s state with renderStatus, and no state without it', () => {
    const { rerender } = renderTaskView({ task: task(), renderStatus: (state) => <b>state is {state}</b> })
    expect(screen.getByText('state is PENDING_USER')).toBeTruthy()

    rerender(
      <Theme>
        <TaskView task={task()} />
      </Theme>,
    )
    expect(screen.queryByText(/state is/)).toBeNull()
  })

  it('gives its forms the search services it is given, and none without them', () => {
    const services: SearchServiceRegistry = {}
    renderTaskView({ task: task(), searchServices: services })
    expect(provided).toEqual([services])

    provided.length = 0
    renderTaskView({ task: task() })
    expect(provided).toEqual([])
  })

  it('shows the on-hold alert to a task on hold without an alert of its own', () => {
    const { rerender } = renderTaskView({ task: task({ state: 'ON_HOLD' }) })
    expect(screen.getByText(defaultTaskRendererLabels.onHold)).toBeTruthy()

    rerender(
      <Theme>
        <TaskView task={task({ state: 'ON_HOLD', alert: 'Waiting for the bank' })} />
      </Theme>,
    )
    expect(screen.getByText('Waiting for the bank')).toBeTruthy()
    expect(screen.queryByText(defaultTaskRendererLabels.onHold)).toBeNull()
  })

  it('uses the words the app gives', () => {
    render(
      <Theme>
        <TaskRendererLabelsProvider labels={{ ...defaultTaskRendererLabels, taskId: 'Reference' }}>
          <TaskView task={task()} />
        </TaskRendererLabelsProvider>
      </Theme>,
    )
    expect(screen.getByText('Reference')).toBeTruthy()
  })

  it('offers the demo auto-fill on an editable form only when given autoFill', () => {
    const autoFill = vi.fn((_schema: unknown, data: Record<string, unknown>) => ({ ...data, name: 'Sample' }))
    const onSubmitForm = vi.fn(() => Promise.resolve())
    const { rerender } = renderTaskView({ task: formTask(), onSubmitForm })
    expect(screen.queryByRole('button', { name: defaultTaskRendererLabels.form.autoFill })).toBeNull()

    rerender(
      <Theme>
        <TaskView task={formTask()} onSubmitForm={onSubmitForm} autoFill={autoFill} />
      </Theme>,
    )
    fireEvent.click(screen.getByRole('button', { name: defaultTaskRendererLabels.form.autoFill }))
    expect(autoFill).toHaveBeenCalled()
  })

  describe("when a refetch finds the task's form", () => {
    function stepTask(stepId: string, name: string): ZoneView {
      return task({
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
      })
    }

    function renderTask(t: ZoneView) {
      const { rerender } = render(
        <Theme>
          <TaskView task={t} />
        </Theme>,
      )
      return (next: ZoneView) =>
        rerender(
          <Theme>
            <TaskView task={next} />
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
      const refetch = renderTask(stepTask('step-1', 'Tea'))
      await typeName('Coffee')

      refetch(stepTask('step-2', 'Milk'))

      await waitFor(() => expect(nameField().value).toBe('Milk'))
    })

    it('on the same step, keeps the input', async () => {
      const refetch = renderTask(stepTask('step-1', 'Tea'))
      await typeName('Coffee')

      refetch(stepTask('step-1', 'Tea'))

      await waitFor(() => expect(nameField().value).toBe('Coffee'))
    })
  })
})
