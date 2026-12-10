import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ListScreen } from '@/components/List/ListScreen'
import type { ListColumn, ListFilter, ListRow, ListView } from '@/components/List/types'
import type { PaginatedResponse } from '@/services/types/common'

// The keys are the text: what each test checks is which message shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

const fetchPage = vi.fn<ListView['fetchPage']>()

const stateFilter: ListFilter = {
  id: 'state',
  placeholder: 'consignments.list.filter.statePlaceholder',
  allLabel: 'consignments.list.filter.allStates',
  options: [
    { value: 'IN_PROGRESS', labelKey: 'consignments.list.filter.inProgress' },
    { value: 'FINISHED', labelKey: 'consignments.list.filter.finished' },
  ],
}

const columns: ListColumn[] = [
  { id: 'item', labelKey: 'consignments.list.table.id', field: '/name' },
  { id: 'state', labelKey: 'consignments.list.table.state', field: '/state' },
  { id: 'created', labelKey: 'consignments.list.table.created', field: '/createdAt', display: 'date' },
]

// A list with a search box and a filter, which each test narrows to what it needs.
const view: ListView = {
  queryKey: 'items',
  fetchPage,
  rowHref: (row) => `/items/${row.id}`,
  messages: {
    title: 'consignments.list.title',
    loading: 'consignments.list.loading',
    error: 'consignments.list.error.loadFailed',
    empty: 'consignments.list.empty.none',
    emptyFiltered: 'consignments.list.empty.filtered',
  },
  search: { placeholder: 'consignments.list.searchPlaceholder' },
  filters: [stateFilter],
  columns,
}

// One page of a 120-row list, so there is always a next page.
function page(offset: number, ids: string[]): PaginatedResponse<ListRow> {
  return {
    items: ids.map((id) => ({ id, name: `Item ${id}`, state: 'IN_PROGRESS', createdAt: '2026-06-15T12:00:00Z' })),
    total: 120,
    offset,
    limit: 50,
  }
}

const emptyPage: PaginatedResponse<ListRow> = { items: [], total: 0, offset: 0, limit: 50 }

function renderScreen(screenView: ListView = view) {
  render(
    <Theme>
      <MemoryRouter>
        <ListScreen view={screenView} />
      </MemoryRouter>
    </Theme>,
  )
}

// The parameters of the latest request for a page.
function lastParams() {
  return fetchPage.mock.lastCall?.[0]
}

function choose(option: string) {
  return async () => {
    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })
    fireEvent.keyDown(await screen.findByRole('option', { name: option }), { key: 'Enter' })
  }
}

// jsdom applies no CSS, so each item renders both as a card (phones) and as a
// table row (md: up); the tests find an item by its text with the *All queries.
describe('ListScreen', () => {
  afterEach(() => {
    fetchPage.mockReset()
  })

  describe('rows', () => {
    it("shows a column with the view's own cell on its card and its table row", async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen({
        ...view,
        columns: [{ id: 'state', labelKey: 'consignments.list.table.state', field: '/state', display: 'badge' }],
        cells: { badge: ({ text }) => <b>badge:{text}</b> },
      })
      await screen.findAllByText('badge:IN_PROGRESS')

      expect(within(screen.getByRole('listitem')).getByText('badge:IN_PROGRESS')).toBeTruthy()
      expect(within(screen.getByRole('table')).getByText('badge:IN_PROGRESS')).toBeTruthy()
    })

    it('loads the first page with no search or filters', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen()

      expect(await screen.findAllByText('Item I-1')).toBeTruthy()
      expect(fetchPage).toHaveBeenCalledWith(
        { offset: 0, limit: 50, q: undefined, filters: {} },
        expect.any(AbortSignal),
      )
    })

    it('shows the title and a header for each column', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen()
      await screen.findAllByText('Item I-1')

      expect(screen.getByRole('heading', { name: 'consignments.list.title' })).toBeTruthy()
      expect(screen.getAllByRole('columnheader').map((header) => header.textContent)).toEqual([
        'consignments.list.table.id',
        'consignments.list.table.state',
        'consignments.list.table.created',
      ])
    })

    it('shows each item as a card on a phone and as a table row from md: up, both opening it', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen()
      await screen.findAllByText('Item I-1')

      const card = screen.getByRole('listitem')
      expect(card.closest('ul')?.className).toContain('md:hidden')
      expect(within(card).getByRole('link').getAttribute('href')).toBe('/items/I-1')

      const table = screen.getByRole('table')
      expect(table.closest('.hidden')?.className).toContain('md:block')
      expect(
        within(table)
          .getByRole('link', { name: /Item I-1/ })
          .getAttribute('href'),
      ).toBe('/items/I-1')
    })

    it('shows the view’s actions in the header', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen({ ...view, actions: () => <button type="button">Add item</button> })
      await screen.findAllByText('Item I-1')

      expect(screen.getByRole('button', { name: 'Add item' })).toBeTruthy()
    })
  })

  describe('paging', () => {
    it('shows a failed load as an error, not an empty list, and retries it', async () => {
      fetchPage.mockRejectedValueOnce(new Error('offline')).mockResolvedValue(page(0, ['I-1']))
      renderScreen()

      expect(await screen.findByText('consignments.list.error.loadFailed')).toBeTruthy()
      expect(screen.queryByText('consignments.list.empty.none')).toBeNull()

      fireEvent.click(screen.getByRole('button', { name: 'Try Again' }))
      expect(await screen.findAllByText('Item I-1')).toBeTruthy()
      expect(screen.queryByText('consignments.list.error.loadFailed')).toBeNull()
    })

    it("drops the previous page's rows and count when the next page fails", async () => {
      fetchPage.mockResolvedValueOnce(page(0, ['I-1'])).mockRejectedValue(new Error('offline'))
      renderScreen()
      await screen.findAllByText('Item I-1')

      fireEvent.click(screen.getByRole('button', { name: 'Next' }))

      expect(await screen.findByText('consignments.list.error.loadFailed')).toBeTruthy()
      expect(screen.queryAllByText('Item I-1')).toHaveLength(0)
      expect(screen.queryByText('120')).toBeNull()
      expect(screen.queryByText('Total: 120')).toBeNull()
    })

    it('keeps the current rows under the loading overlay while the next page loads', async () => {
      let resolveNext: (result: PaginatedResponse<ListRow>) => void = () => {}
      fetchPage
        .mockResolvedValueOnce(page(0, ['I-1']))
        .mockReturnValueOnce(new Promise((resolve) => (resolveNext = resolve)))
      renderScreen()
      await screen.findAllByText('Item I-1')

      fireEvent.click(screen.getByRole('button', { name: 'Next' }))

      await waitFor(() => expect(lastParams()?.offset).toBe(50))
      expect(within(screen.getByRole('status')).getByText('consignments.list.loading')).toBeTruthy()
      expect(screen.getAllByText('Item I-1')).not.toHaveLength(0)

      resolveNext(page(50, ['I-51']))
      expect(await screen.findAllByText('Item I-51')).toBeTruthy()
      expect(screen.queryAllByText('Item I-1')).toHaveLength(0)
    })
  })

  describe('search', () => {
    it('returns to the first page when the search changes', async () => {
      fetchPage.mockImplementation(({ offset }) => Promise.resolve(page(offset, [`I-${offset + 1}`])))
      renderScreen()
      await screen.findAllByText('Item I-1')
      fireEvent.click(screen.getByRole('button', { name: 'Next' }))
      await screen.findAllByText('Item I-51')

      fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
        target: { value: 'tea' },
      })

      // The search is debounced, so the request waits for typing to pause.
      await waitFor(() =>
        expect(fetchPage).toHaveBeenLastCalledWith(
          { offset: 0, limit: 50, q: 'tea', filters: {} },
          expect.any(AbortSignal),
        ),
      )
    })

    it('does not request on each keystroke', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen()
      await screen.findAllByText('Item I-1')
      fetchPage.mockClear()

      const box = screen.getByPlaceholderText('consignments.list.searchPlaceholder')
      fireEvent.change(box, { target: { value: 't' } })
      fireEvent.change(box, { target: { value: 'te' } })
      fireEvent.change(box, { target: { value: 'tea' } })

      await waitFor(() => expect(lastParams()?.q).toBe('tea'))
      expect(fetchPage).toHaveBeenCalledTimes(1)
    })

    it('searches for nothing again once the text is cleared', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen()
      await screen.findAllByText('Item I-1')
      const box = screen.getByPlaceholderText('consignments.list.searchPlaceholder')
      fireEvent.change(box, { target: { value: 'tea' } })
      await waitFor(() => expect(lastParams()?.q).toBe('tea'))

      fireEvent.change(box, { target: { value: '' } })

      await waitFor(() => expect(lastParams()?.q).toBeUndefined())
    })
  })

  describe('filters', () => {
    it('returns to the first page when a filter changes', async () => {
      fetchPage.mockImplementation(({ offset }) => Promise.resolve(page(offset, [`I-${offset + 1}`])))
      renderScreen()
      await screen.findAllByText('Item I-1')
      fireEvent.click(screen.getByRole('button', { name: 'Next' }))
      await screen.findAllByText('Item I-51')

      await choose('consignments.list.filter.finished')()

      await waitFor(() =>
        expect(fetchPage).toHaveBeenLastCalledWith(
          { offset: 0, limit: 50, q: undefined, filters: { state: 'FINISHED' } },
          expect.any(AbortSignal),
        ),
      )
    })

    it('stops sending a filter once its all item is chosen', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen()
      await screen.findAllByText('Item I-1')
      await choose('consignments.list.filter.finished')()
      await waitFor(() => expect(lastParams()?.filters).toEqual({ state: 'FINISHED' }))

      await choose('consignments.list.filter.allStates')()

      await waitFor(() => expect(lastParams()?.filters).toEqual({}))
    })
  })

  describe('toolbar', () => {
    it('is left out of a list with neither search nor filters', async () => {
      fetchPage.mockResolvedValue(page(0, ['I-1']))
      renderScreen({ ...view, search: undefined, filters: undefined })
      await screen.findAllByText('Item I-1')

      expect(screen.queryByRole('textbox')).toBeNull()
      expect(screen.queryByRole('combobox')).toBeNull()
    })
  })

  describe('an empty list', () => {
    it('says there is nothing yet', async () => {
      fetchPage.mockResolvedValue(emptyPage)
      renderScreen()

      expect(await screen.findByText('consignments.list.empty.none')).toBeTruthy()
    })

    it('says nothing matches while a search is on', async () => {
      fetchPage.mockResolvedValue(emptyPage)
      renderScreen()
      await screen.findByText('consignments.list.empty.none')

      fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
        target: { value: 'zzz' },
      })

      expect(await screen.findByText('consignments.list.empty.filtered')).toBeTruthy()
    })

    it('says nothing matches while a filter is on', async () => {
      fetchPage.mockResolvedValue(emptyPage)
      renderScreen()
      await screen.findByText('consignments.list.empty.none')

      await choose('consignments.list.filter.finished')()

      expect(await screen.findByText('consignments.list.empty.filtered')).toBeTruthy()
    })

    it('says there is nothing yet when the view has no message for a narrowed list', async () => {
      fetchPage.mockResolvedValue(emptyPage)
      renderScreen({ ...view, messages: { ...view.messages, emptyFiltered: undefined } })
      await screen.findByText('consignments.list.empty.none')

      fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
        target: { value: 'zzz' },
      })

      await waitFor(() => expect(lastParams()?.q).toBe('zzz'))
      expect(screen.getByText('consignments.list.empty.none')).toBeTruthy()
      expect(screen.queryByText('consignments.list.empty.filtered')).toBeNull()
    })
  })
})
