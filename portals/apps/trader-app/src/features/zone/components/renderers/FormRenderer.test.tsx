import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Theme } from '@radix-ui/themes'
import { SearchServiceProvider, type SearchService } from '@opennsw/jsonforms-renderers'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FormRenderer } from '@/features/zone/components/renderers/FormRenderer'
import type { AutoFill, FormPayload, Handle, ZoneAction } from '@/features/zone/types'

const schema = {
  type: 'object',
  properties: { name: { type: 'string', title: 'Name' } },
  required: ['name'],
} as FormPayload['schema']

const uiSchema = {
  type: 'VerticalLayout',
  elements: [{ type: 'Control', scope: '#/properties/name' }],
} as FormPayload['uiSchema']

const draft: Handle = { command: 'save', label: 'Save as Draft', element: 'draft_action' }
const submit: Handle = { command: 'submit', label: 'Submit', element: 'primary_action' }
const sendBack: Handle = { command: 'send_back', label: 'Send Back for Amendment', element: 'secondary_action' }
const withdraw: Handle = { command: 'withdraw', label: 'Withdraw Application', element: 'danger_action' }

function renderForm(
  data: Record<string, unknown>,
  onAction: ZoneAction,
  handles = [draft, submit, sendBack, withdraw],
) {
  render(
    <Theme>
      <FormRenderer payload={{ schema, uiSchema, data }} handles={handles} onAction={onAction} />
    </Theme>,
  )
}

// The form's own button for a handle. While a dialog is open the rest of the
// page is hidden from the accessibility tree, so this looks only when none is.
function formButton(name: string) {
  return screen.getByRole('button', { name })
}

// Types into the form's one field, under fake timers. JsonForms reports the
// form's data a moment after mount and after each edit: the first report is
// what counts as saved, so the edit waits for it, and the autosave timer
// starts from the edit's own report.
async function typeName(value: string) {
  await act(async () => vi.advanceTimersByTimeAsync(100))
  fireEvent.change(screen.getByRole('textbox'), { target: { value } })
  await act(async () => vi.advanceTimersByTimeAsync(100))
}

describe('FormRenderer', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('asks before a primary action, and sends it once confirmed', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({ name: 'Tea' }, onAction)

    fireEvent.click(formButton('Submit'))

    const dialog = screen.getByRole('alertdialog', { name: 'Submit?' })
    expect(within(dialog).getByText(/cannot be changed or undone/)).toBeTruthy()
    expect(onAction).not.toHaveBeenCalled()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Submit' }))

    expect(onAction).toHaveBeenCalledWith('submit', { name: 'Tea' }, { draft: false })
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
  })

  it('sends nothing when the user goes back', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({ name: 'Tea' }, onAction)

    fireEvent.click(formButton('Submit'))
    fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Go back' }))

    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(onAction).not.toHaveBeenCalled()
  })

  it('shows the missing fields, not the dialog, when a primary action needs a complete form', () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({}, onAction)

    fireEvent.click(formButton('Submit'))

    expect(screen.getByText('Please fill in all required fields.')).toBeTruthy()
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(onAction).not.toHaveBeenCalled()
  })

  it('asks before a secondary action, which sends an incomplete form', () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({}, onAction)

    fireEvent.click(formButton('Send Back for Amendment'))
    const dialog = screen.getByRole('alertdialog', { name: 'Send Back for Amendment?' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Send Back for Amendment' }))

    expect(onAction).toHaveBeenCalledWith('send_back', {}, { draft: false })
  })

  it('saves a draft at once, without asking', () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({}, onAction)

    fireEvent.click(formButton('Save as Draft'))

    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(onAction).toHaveBeenCalledWith('save', {}, { draft: true })
  })

  it('colours the confirm button of a danger action red', () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({ name: 'Tea' }, onAction)

    fireEvent.click(formButton('Withdraw Application'))

    const dialog = screen.getByRole('alertdialog', { name: 'Withdraw Application?' })
    expect(within(dialog).getByRole('button', { name: 'Withdraw Application' }).getAttribute('data-accent-color')).toBe(
      'red',
    )
  })

  it("shows the handle's own title and description in the dialog", () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const handle: Handle = {
      ...withdraw,
      pre_confirm: { title: 'Withdraw this application?', description: 'The reviewing office will no longer see it.' },
    }
    renderForm({ name: 'Tea' }, onAction, [handle])

    fireEvent.click(formButton('Withdraw Application'))

    const dialog = screen.getByRole('alertdialog', { name: 'Withdraw this application?' })
    expect(within(dialog).getByText('The reviewing office will no longer see it.')).toBeTruthy()
  })

  it('keeps the default for a title or description the handle leaves out', () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({ name: 'Tea' }, onAction, [
      { ...submit, pre_confirm: { description: 'The reviewing office receives it.' } },
    ])

    fireEvent.click(formButton('Submit'))

    const dialog = screen.getByRole('alertdialog', { name: 'Submit?' })
    expect(within(dialog).getByText('The reviewing office receives it.')).toBeTruthy()
  })

  it('sends a handle at once when its pre_confirm says skip', () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({}, onAction, [{ ...sendBack, pre_confirm: { skip: true } }])

    fireEvent.click(formButton('Send Back for Amendment'))

    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(onAction).toHaveBeenCalledWith('send_back', {}, { draft: false })
  })

  it('still shows the missing fields for a skipped handle that needs a complete form', () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({}, onAction, [{ ...submit, pre_confirm: { skip: true } }])

    fireEvent.click(formButton('Submit'))

    expect(screen.getByText('Please fill in all required fields.')).toBeTruthy()
    expect(onAction).not.toHaveBeenCalled()
  })

  it('keeps the dialog open and busy while the action is in flight', async () => {
    let finish: () => void = () => {}
    const onAction = vi.fn<ZoneAction>(() => new Promise<void>((resolve) => (finish = resolve)))
    renderForm({ name: 'Tea' }, onAction)

    fireEvent.click(formButton('Submit'))
    const dialog = screen.getByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Submit' }))

    expect(within(dialog).getByRole('button', { name: 'Go back' }).hasAttribute('disabled')).toBe(true)
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(screen.getByRole('alertdialog')).toBe(dialog)
    expect(onAction).toHaveBeenCalledTimes(1)

    act(() => finish())
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
  })

  it('closes the dialog and enables the buttons again when the action fails', async () => {
    const onAction = vi.fn<ZoneAction>().mockRejectedValue(new Error('rejected'))
    renderForm({ name: 'Tea' }, onAction)

    fireEvent.click(formButton('Submit'))
    fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Submit' }))

    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(formButton('Submit').hasAttribute('disabled')).toBe(false)
  })

  it('autosaves a draft without asking', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({ name: 'Tea' }, onAction)
    await typeName('Coffee')

    await act(async () => vi.advanceTimersByTimeAsync(30_000))

    expect(onAction).toHaveBeenCalledWith('save', { name: 'Coffee' }, { draft: true })
    expect(screen.queryByRole('alertdialog')).toBeNull()
  })

  it('holds the autosave while the dialog is open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderForm({ name: 'Tea' }, onAction)
    await typeName('Coffee')

    fireEvent.click(formButton('Submit'))
    await act(async () => vi.advanceTimersByTimeAsync(30_000))

    expect(onAction).not.toHaveBeenCalled()
    expect(screen.getByRole('alertdialog', { name: 'Submit?' })).toBeTruthy()
  })
})

// Refetching the task (the task screen's Refresh, a claim or a release)
// rerenders the mounted form with a freshly parsed payload: equal content,
// new objects.
describe('FormRenderer on a refetched task', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  function renderRefetchable(data: Record<string, unknown>, onAction: ZoneAction) {
    const form = (payload: FormPayload) => (
      <Theme>
        <FormRenderer payload={payload} handles={[draft, submit]} onAction={onAction} />
      </Theme>
    )
    const { rerender } = render(form({ schema, uiSchema, data }))
    return {
      refetch: (refetched: Record<string, unknown>, parts: { schema?: boolean; uiSchema?: boolean } = {}) =>
        act(async () => {
          rerender(
            form({
              schema: parts.schema === false ? schema : structuredClone(schema),
              uiSchema: parts.uiSchema === false ? uiSchema : structuredClone(uiSchema),
              data: refetched,
            }),
          )
          await vi.advanceTimersByTimeAsync(100)
        }),
    }
  }

  const nameField = () => screen.getByRole<HTMLInputElement>('textbox')

  it('keeps a saved draft on screen, and does not save it again', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { refetch } = renderRefetchable({ name: 'Tea' }, onAction)
    await typeName('Coffee')
    fireEvent.click(formButton('Save as Draft'))
    await act(async () => vi.advanceTimersByTimeAsync(100))

    await refetch({ name: 'Coffee' })
    await act(async () => vi.advanceTimersByTimeAsync(30_000))

    expect(nameField().value).toBe('Coffee')
    expect(onAction).toHaveBeenCalledTimes(1)
    expect(onAction).toHaveBeenCalledWith('save', { name: 'Coffee' }, { draft: true })
  })

  it('keeps unsaved input, and autosaves it rather than the data the form opened with', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { refetch } = renderRefetchable({ name: 'Tea' }, onAction)
    await typeName('Coffee')

    await refetch({ name: 'Tea' })
    await act(async () => vi.advanceTimersByTimeAsync(30_000))

    expect(nameField().value).toBe('Coffee')
    expect(onAction).toHaveBeenCalledTimes(1)
    expect(onAction).toHaveBeenCalledWith('save', { name: 'Coffee' }, { draft: true })
  })

  it('keeps input when only the uiSchema is a new object', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { refetch } = renderRefetchable({ name: 'Tea' }, onAction)
    await typeName('Coffee')

    await refetch({ name: 'Tea' }, { schema: false })

    expect(nameField().value).toBe('Coffee')
  })

  it('keeps input when only the schema is a new object', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { refetch } = renderRefetchable({ name: 'Tea' }, onAction)
    await typeName('Coffee')

    await refetch({ name: 'Tea' }, { uiSchema: false })

    expect(nameField().value).toBe('Coffee')
  })

  it('saves nothing when nothing was entered', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { refetch } = renderRefetchable({ name: 'Tea' }, onAction)
    await act(async () => vi.advanceTimersByTimeAsync(100))

    await refetch({ name: 'Tea' })
    await act(async () => vi.advanceTimersByTimeAsync(30_000))

    expect(nameField().value).toBe('Tea')
    expect(onAction).not.toHaveBeenCalled()
  })
})

describe('FormRenderer with an x-search field', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  const searchSchema = {
    type: 'object',
    properties: {
      item: { type: 'string', title: 'Item', 'x-search': { service: 'items' } },
      note: { type: 'string', title: 'Note' },
    },
  } as FormPayload['schema']
  const searchUiSchema = {
    type: 'VerticalLayout',
    elements: [
      { type: 'Control', scope: '#/properties/item' },
      { type: 'Control', scope: '#/properties/note' },
    ],
  } as FormPayload['uiSchema']

  const items = new Map([['A1', { id: 'A1', name: 'Apple' }]])
  const searchItems: SearchService['search'] = () => Promise.resolve({ options: [...items.values()] })
  const resolveItem = (value: string) => Promise.resolve(items.get(value))

  // An items service whose lookups answer only when the test says so.
  function deferredItems() {
    const answers: Array<() => void> = []
    const service: SearchService = {
      search: searchItems,
      resolve: (value) => new Promise((done) => answers.push(() => done(items.get(value)))),
    }
    return { service, answerAll: () => answers.splice(0).forEach((answer) => answer()) }
  }

  function renderSearchForm(
    data: Record<string, unknown>,
    onAction: ZoneAction,
    service: SearchService,
    handles: Handle[] = [draft, submit],
  ) {
    render(
      <Theme>
        <SearchServiceProvider services={{ items: service }}>
          <FormRenderer
            payload={{ schema: searchSchema, uiSchema: searchUiSchema, data }}
            handles={handles}
            onAction={onAction}
          />
        </SearchServiceProvider>
      </Theme>,
    )
  }

  const known: SearchService = { search: searchItems, resolve: resolveItem }

  it('refuses a value the service does not know, and shows why on the field', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderSearchForm({ item: 'XXX' }, onAction, known)

    expect(screen.queryByText('Choose one of the options in the list.')).toBeNull()
    await waitFor(() => expect(formButton('Submit').hasAttribute('disabled')).toBe(false))
    fireEvent.click(formButton('Submit'))

    expect(await screen.findByText('Choose one of the options in the list.')).toBeTruthy()
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(onAction).not.toHaveBeenCalled()
  })

  it('submits a value the service knows', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    renderSearchForm({ item: 'A1' }, onAction, known)

    await act(() => Promise.resolve())
    fireEvent.click(formButton('Submit'))

    expect(await screen.findByRole('alertdialog', { name: 'Submit?' })).toBeTruthy()
  })

  it('waits for a pending check, then asks to confirm', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { service, answerAll } = deferredItems()
    renderSearchForm({ item: 'A1' }, onAction, service)

    await act(() => Promise.resolve())
    fireEvent.click(formButton('Submit'))

    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(formButton('Checking…').hasAttribute('disabled')).toBe(true)
    // The other buttons stay usable while the check is out.
    expect(formButton('Save as Draft').hasAttribute('disabled')).toBe(false)

    await act(() => {
      answerAll()
      return Promise.resolve()
    })

    expect(await screen.findByRole('alertdialog', { name: 'Submit?' })).toBeTruthy()
  })

  it('waits for a pending check, then shows the error when it fails', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { service, answerAll } = deferredItems()
    renderSearchForm({ item: 'XXX' }, onAction, service)

    await act(() => Promise.resolve())
    fireEvent.click(formButton('Submit'))
    await act(() => {
      answerAll()
      return Promise.resolve()
    })

    expect(await screen.findByText('Choose one of the options in the list.')).toBeTruthy()
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(formButton('Submit').hasAttribute('disabled')).toBe(false)
  })

  it('drops a waiting click when the form changes before the check answers', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { service, answerAll } = deferredItems()
    const skip: Handle = { ...submit, pre_confirm: { skip: true } }
    renderSearchForm({ item: 'A1' }, onAction, service, [draft, skip])

    await act(() => Promise.resolve())
    fireEvent.click(formButton('Submit'))
    expect(formButton('Checking…')).toBeTruthy()

    fireEvent.change(screen.getByRole('textbox', { name: 'Note' }), { target: { value: 'changed' } })
    await waitFor(() => expect(formButton('Submit').hasAttribute('disabled')).toBe(false))
    await act(() => {
      answerAll()
      return Promise.resolve()
    })
    await act(() => new Promise((done) => setTimeout(done, 50)))

    expect(onAction).not.toHaveBeenCalled()
  })

  it('goes on with a waiting click only once an autosave in flight has ended', async () => {
    vi.useFakeTimers()
    let endDraft = () => {}
    const onAction = vi.fn<ZoneAction>((_command, _data, options) =>
      options?.draft ? new Promise<void>((done) => (endDraft = done)) : Promise.resolve(),
    )
    const { service, answerAll } = deferredItems()
    renderSearchForm({ item: 'A1' }, onAction, service)
    // Lets JsonForms report the data, and the effects and timers that follow run.
    const settle = () => act(async () => vi.advanceTimersByTimeAsync(100))

    await settle()
    fireEvent.change(screen.getByRole('textbox', { name: 'Note' }), { target: { value: 'unsaved' } })
    await settle()

    // Submit waits for the check; the autosave starts a draft save meanwhile.
    fireEvent.click(formButton('Submit'))
    await act(async () => vi.advanceTimersByTimeAsync(30_000))
    expect(onAction).toHaveBeenCalledWith('save', { item: 'A1', note: 'unsaved' }, { draft: true })

    await act(() => {
      answerAll()
      return Promise.resolve()
    })
    await settle()
    await settle()
    expect(screen.queryByRole('alertdialog')).toBeNull()

    await act(() => {
      endDraft()
      return Promise.resolve()
    })
    await settle()
    await settle()
    expect(screen.getByRole('alertdialog', { name: 'Submit?' })).toBeTruthy()
  })

  it('saves a draft with an unknown value, without waiting', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const { service } = deferredItems()
    renderSearchForm({ item: 'XXX' }, onAction, service)

    await act(() => Promise.resolve())
    fireEvent.click(formButton('Save as Draft'))

    expect(onAction).toHaveBeenCalledWith('save', { item: 'XXX' }, { draft: true })
  })

  it('checks a failed lookup again when a submit is refused', async () => {
    const onAction = vi.fn<ZoneAction>().mockResolvedValue(undefined)
    const resolve = vi
      .fn<NonNullable<SearchService['resolve']>>()
      .mockRejectedValueOnce(new Error('offline'))
      .mockImplementation(resolveItem)
    renderSearchForm({ item: 'A1' }, onAction, { search: searchItems, resolve })

    await waitFor(() => expect(resolve).toHaveBeenCalledTimes(1))
    await act(() => Promise.resolve())
    fireEvent.click(formButton('Submit'))

    expect(await screen.findByText(/couldn't be checked/)).toBeTruthy()
    await waitFor(() => expect(resolve).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.queryByText(/couldn't be checked/)).toBeNull())

    fireEvent.click(formButton('Submit'))
    expect(await screen.findByRole('alertdialog', { name: 'Submit?' })).toBeTruthy()
  })

  it('shows no x-search error on a read-only form', async () => {
    const resolve = vi.fn<NonNullable<SearchService['resolve']>>().mockResolvedValue(undefined)
    render(
      <Theme>
        <SearchServiceProvider services={{ items: { search: searchItems, resolve } }}>
          <FormRenderer payload={{ schema: searchSchema, uiSchema: searchUiSchema, data: { item: 'XXX' } }} />
        </SearchServiceProvider>
      </Theme>,
    )

    await act(() => Promise.resolve())
    expect(screen.queryByText('Choose one of the options in the list.')).toBeNull()
  })
})

describe('FormRenderer with autoFill', () => {
  const fillName: AutoFill = (_schema, data) => ({ ...data, name: 'Sample' })

  function renderAutoFillForm({ autoFill, onAction }: { autoFill?: AutoFill; onAction?: ZoneAction }) {
    render(
      <Theme>
        <FormRenderer
          payload={{ schema, uiSchema, data: {} }}
          handles={[submit]}
          onAction={onAction}
          autoFill={autoFill}
        />
      </Theme>,
    )
  }

  it('offers no demo button without autoFill', () => {
    renderAutoFillForm({ onAction: vi.fn(() => Promise.resolve()) })
    expect(screen.queryByRole('button', { name: 'Demo - Auto Fill' })).toBeNull()
  })

  it('fills the form with what autoFill returns', async () => {
    const autoFill = vi.fn(fillName)
    renderAutoFillForm({ autoFill, onAction: vi.fn(() => Promise.resolve()) })

    fireEvent.click(screen.getByRole('button', { name: 'Demo - Auto Fill' }))

    expect(autoFill).toHaveBeenCalledWith(schema, expect.any(Object))
    await waitFor(() => expect(screen.getByRole<HTMLInputElement>('textbox').value).toBe('Sample'))
  })

  it('offers no demo button on a read-only form', () => {
    renderAutoFillForm({ autoFill: vi.fn(fillName) })
    expect(screen.queryByRole('button', { name: 'Demo - Auto Fill' })).toBeNull()
  })
})
