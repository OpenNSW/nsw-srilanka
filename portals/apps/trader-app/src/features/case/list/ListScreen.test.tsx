import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ListScreen } from '@/features/case/list/ListScreen'
import type { ListConfig } from '@/features/case/list/types'
import type { PaginatedResponse } from '@/services/types/common'

// The keys are the text: what each test checks is which message shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

interface Row {
  id: string
  name: string
  state: string
}

const fetchPage = vi.fn<ListConfig<Row>['fetchPage']>()

const baseConfig: ListConfig<Row> = {
  queryKey: 'rows',
  fetchPage,
  rowHref: (row) => `/rows/${row.id}`,
  messages: {
    title: 'cases.list.title',
    loading: 'cases.list.loading',
    error: 'cases.list.error',
    empty: 'cases.list.empty',
  },
  columns: [
    { id: 'name', header: 'cases.list.table.id', cell: (row) => row.name },
    { id: 'state', header: 'cases.list.table.state', cell: (row) => `state ${row.state}` },
  ],
}

// A config with a search box and state filter, as the consignment list has.
const filteredConfig: ListConfig<Row> = {
  ...baseConfig,
  messages: { ...baseConfig.messages, emptyFiltered: 'consignments.list.empty.filtered' },
  search: { placeholder: 'consignments.list.searchPlaceholder' },
  stateFilter: true,
}

// One page of a 120-row list, so there is always a next page.
function page(offset: number, ids: string[]): PaginatedResponse<Row> {
  return {
    items: ids.map((id) => ({ id, name: `Row ${id}`, state: 'IN_PROGRESS' })),
    total: 120,
    offset,
    limit: 50,
  }
}

// Each page holds one row, named after its offset: Row R-1, Row R-51, ...
function servePages() {
  fetchPage.mockImplementation(({ offset }) => Promise.resolve(page(offset, [`R-${offset + 1}`])))
}

function renderScreen(config: ListConfig<Row> = baseConfig) {
  render(
    <Theme>
      <MemoryRouter>
        <ListScreen config={config} />
      </MemoryRouter>
    </Theme>,
  )
}

async function goToSecondPage() {
  await screen.findAllByText('Row R-1')
  fireEvent.click(screen.getByRole('button', { name: 'Next' }))
  await screen.findAllByText('Row R-51')
}

// jsdom applies no CSS, so each row renders both as a card (phones) and as a
// table row (md: up); the tests find a row by its text with the *All queries.
describe('ListScreen', () => {
  afterEach(() => {
    fetchPage.mockReset()
  })

  it('loads the first page, unsearched and unfiltered', async () => {
    fetchPage.mockResolvedValue(page(0, ['R-1']))
    renderScreen(filteredConfig)

    expect(await screen.findAllByText('Row R-1')).toBeTruthy()
    expect(fetchPage).toHaveBeenCalledWith(
      { offset: 0, limit: 50, q: undefined, state: undefined },
      expect.any(AbortSignal),
    )
  })

  it("shows the title, the row count and the config's actions in the header", async () => {
    fetchPage.mockResolvedValue(page(0, ['R-1']))
    renderScreen({ ...baseConfig, actions: <button type="button">Create</button> })
    await screen.findAllByText('Row R-1')

    expect(screen.getByRole('heading', { name: /cases\.list\.title/ })).toBeTruthy()
    expect(screen.getByText('Total: 120')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Create' })).toBeTruthy()
  })

  it("builds the table from the config's columns, the first cell holding the row's link", async () => {
    fetchPage.mockResolvedValue(page(0, ['R-1']))
    renderScreen()
    await screen.findAllByText('Row R-1')

    const table = screen.getByRole('table')
    expect(table.closest('.hidden')?.className).toContain('md:block')
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual(['cases.list.table.id', 'cases.list.table.state'])
    const [nameCell, stateCell] = within(table).getAllByRole('cell')
    expect(within(nameCell).getByRole('link', { name: 'Row R-1' }).getAttribute('href')).toBe('/rows/R-1')
    expect(stateCell.textContent).toBe('state IN_PROGRESS')
    expect(within(stateCell).queryByRole('link')).toBeNull()
  })

  it('shows each row as a card on a phone, opening it', async () => {
    fetchPage.mockResolvedValue(page(0, ['R-1']))
    renderScreen()
    await screen.findAllByText('Row R-1')

    const card = screen.getByRole('listitem')
    expect(card.closest('ul')?.className).toContain('md:hidden')
    expect(within(card).getByRole('link').getAttribute('href')).toBe('/rows/R-1')
  })

  it('has no search box or state filter unless the config asks for them', async () => {
    fetchPage.mockResolvedValue(page(0, ['R-1']))
    renderScreen()
    await screen.findAllByText('Row R-1')

    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  it('shows a failed load as an error, not an empty list, and retries it', async () => {
    fetchPage.mockRejectedValueOnce(new Error('offline')).mockResolvedValue(page(0, ['R-1']))
    renderScreen()

    expect(await screen.findByText('cases.list.error')).toBeTruthy()
    expect(screen.queryByText('cases.list.empty')).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Try Again' }))
    expect(await screen.findAllByText('Row R-1')).toBeTruthy()
    expect(screen.queryByText('cases.list.error')).toBeNull()
  })

  it("drops the previous page's rows and count when the next page fails", async () => {
    fetchPage.mockResolvedValueOnce(page(0, ['R-1'])).mockRejectedValue(new Error('offline'))
    renderScreen()
    await screen.findAllByText('Row R-1')

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))

    expect(await screen.findByText('cases.list.error')).toBeTruthy()
    expect(screen.queryAllByText('Row R-1')).toHaveLength(0)
    expect(screen.queryByText('Total: 120')).toBeNull()
  })

  it('keeps the current rows under the loading overlay while the next page loads', async () => {
    let resolveNext: (result: PaginatedResponse<Row>) => void = () => {}
    fetchPage
      .mockResolvedValueOnce(page(0, ['R-1']))
      .mockReturnValueOnce(new Promise((resolve) => (resolveNext = resolve)))
    renderScreen()
    await screen.findAllByText('Row R-1')

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))

    await waitFor(() => expect(fetchPage.mock.lastCall?.[0].offset).toBe(50))
    expect(within(screen.getByRole('status')).getByText('cases.list.loading')).toBeTruthy()
    expect(screen.getAllByText('Row R-1')).not.toHaveLength(0)

    resolveNext(page(50, ['R-51']))
    expect(await screen.findAllByText('Row R-51')).toBeTruthy()
    expect(screen.queryAllByText('Row R-1')).toHaveLength(0)
  })

  it('searches from the first page once typing pauses', async () => {
    servePages()
    renderScreen(filteredConfig)
    await goToSecondPage()

    fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
      target: { value: 'tea' },
    })

    await waitFor(() =>
      expect(fetchPage).toHaveBeenLastCalledWith(
        { offset: 0, limit: 50, q: 'tea', state: undefined },
        expect.any(AbortSignal),
      ),
    )
  })

  it('filters by state from the first page', async () => {
    servePages()
    renderScreen(filteredConfig)
    await goToSecondPage()

    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })
    fireEvent.keyDown(await screen.findByRole('option', { name: 'common.stateFilter.finished' }), { key: 'Enter' })

    await waitFor(() =>
      expect(fetchPage).toHaveBeenLastCalledWith(
        { offset: 0, limit: 50, q: undefined, state: 'FINISHED' },
        expect.any(AbortSignal),
      ),
    )
  })

  it('says the list is empty, or that nothing matches while it is narrowed', async () => {
    fetchPage.mockResolvedValue({ items: [], total: 0, offset: 0, limit: 50 })
    renderScreen(filteredConfig)
    expect(await screen.findByText('cases.list.empty')).toBeTruthy()

    fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
      target: { value: 'tea' },
    })

    expect(await screen.findByText('consignments.list.empty.filtered')).toBeTruthy()
    expect(screen.queryByText('cases.list.empty')).toBeNull()
  })
})
