import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ListToolbar } from '@/components/List/ListToolbar'
import type { ListFilter } from '@/components/List/types'

// The keys are the text: what each test checks is which label shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

const stateFilter: ListFilter = {
  id: 'state',
  placeholder: 'consignments.list.filter.statePlaceholder',
  allLabel: 'consignments.list.filter.allStates',
  options: [
    { value: 'IN_PROGRESS', labelKey: 'consignments.list.filter.inProgress' },
    { value: 'FINISHED', labelKey: 'consignments.list.filter.finished' },
  ],
}

const search = { placeholder: 'consignments.list.searchPlaceholder' } as const

type Props = Parameters<typeof ListToolbar>[0]

function renderToolbar(props: Partial<Props> = {}) {
  const onSearchTextChange = vi.fn()
  const onFilterChange = vi.fn()
  const view = render(
    <Theme>
      <ListToolbar
        search={search}
        searchText=""
        onSearchTextChange={onSearchTextChange}
        loading={false}
        filters={[stateFilter]}
        filterValues={{}}
        onFilterChange={onFilterChange}
        {...props}
      />
    </Theme>,
  )
  return { ...view, onSearchTextChange, onFilterChange }
}

describe('ListToolbar', () => {
  it('shows neither a search box nor dropdowns for a list that has neither', () => {
    renderToolbar({ search: undefined, filters: undefined })

    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  it('shows no dropdowns for an empty list of filters', () => {
    renderToolbar({ filters: [] })

    expect(screen.getByRole('textbox')).toBeTruthy()
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  describe('search', () => {
    it('shows the search text under its placeholder', () => {
      renderToolbar({ searchText: 'tea' })

      const box = screen.getByPlaceholderText('consignments.list.searchPlaceholder')
      expect((box as HTMLInputElement).value).toBe('tea')
    })

    it('reports what is typed', () => {
      const { onSearchTextChange } = renderToolbar()

      fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
        target: { value: 'tea' },
      })

      expect(onSearchTextChange).toHaveBeenCalledWith('tea')
    })

    it('swaps the icon for a spinner while loading with text entered', () => {
      const { container } = renderToolbar({ searchText: 'tea', loading: true })

      expect(container.querySelector('.rt-Spinner')).not.toBeNull()
    })

    it('keeps the icon while loading with no text', () => {
      const { container } = renderToolbar({ searchText: '', loading: true })

      expect(container.querySelector('.rt-Spinner')).toBeNull()
    })

    it('keeps the icon when not loading', () => {
      const { container } = renderToolbar({ searchText: 'tea', loading: false })

      expect(container.querySelector('.rt-Spinner')).toBeNull()
    })

    it('is left out of a list with filters only', () => {
      renderToolbar({ search: undefined })

      expect(screen.queryByRole('textbox')).toBeNull()
      expect(screen.getAllByRole('combobox')).toHaveLength(1)
    })
  })

  describe('filters', () => {
    it('shows one dropdown per filter, on its placeholder or chosen value', () => {
      renderToolbar({ filterValues: { state: 'FINISHED' } })

      const [dropdown] = screen.getAllByRole('combobox')
      expect(dropdown.textContent).toContain('consignments.list.filter.finished')
    })

    it('shows the all item first, then the options', async () => {
      renderToolbar()

      fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })

      const options = await screen.findAllByRole('option')
      expect(options.map((option) => option.textContent)).toEqual([
        'consignments.list.filter.allStates',
        'consignments.list.filter.inProgress',
        'consignments.list.filter.finished',
      ])
    })

    it('reports the chosen value by filter id', async () => {
      const { onFilterChange } = renderToolbar()

      fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })
      fireEvent.keyDown(await screen.findByRole('option', { name: 'consignments.list.filter.finished' }), {
        key: 'Enter',
      })

      expect(onFilterChange).toHaveBeenCalledWith('state', 'FINISHED')
    })

    it('reports undefined when the all item is chosen', async () => {
      const { onFilterChange } = renderToolbar({ filterValues: { state: 'FINISHED' } })

      fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })
      fireEvent.keyDown(await screen.findByRole('option', { name: 'consignments.list.filter.allStates' }), {
        key: 'Enter',
      })

      expect(onFilterChange).toHaveBeenCalledWith('state', undefined)
    })
  })
})
