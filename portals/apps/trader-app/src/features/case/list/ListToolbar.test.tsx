import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ComponentProps } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { ListToolbar } from '@/features/case/list/ListToolbar'

// The keys are the text: what each test checks is which message shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

function renderToolbar(props: Partial<ComponentProps<typeof ListToolbar>> = {}) {
  const handlers = { onSearchTextChange: vi.fn(), onStateChange: vi.fn() }
  const { container } = render(
    <Theme>
      <ListToolbar searchText="" loading={false} stateFilter={false} state={undefined} {...handlers} {...props} />
    </Theme>,
  )
  return { container, ...handlers }
}

async function chooseState(name: string) {
  fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' })
  fireEvent.keyDown(await screen.findByRole('option', { name }), { key: 'Enter' })
}

describe('ListToolbar', () => {
  it('renders nothing for a list without a search box or state filter', () => {
    renderToolbar()

    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  it('reports what is typed in the search box', () => {
    const { onSearchTextChange } = renderToolbar({ searchPlaceholder: 'consignments.list.searchPlaceholder' })

    fireEvent.change(screen.getByPlaceholderText('consignments.list.searchPlaceholder'), {
      target: { value: 'tea' },
    })

    expect(onSearchTextChange).toHaveBeenCalledWith('tea')
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  it('reports the chosen state', async () => {
    const { onStateChange } = renderToolbar({ stateFilter: true })
    expect(screen.queryByRole('textbox')).toBeNull()

    await chooseState('common.stateFilter.finished')

    expect(onStateChange).toHaveBeenCalledWith('FINISHED')
  })

  it('reports no state when all states are chosen again', async () => {
    const { onStateChange } = renderToolbar({ stateFilter: true, state: 'FINISHED' })

    await chooseState('common.stateFilter.all')

    expect(onStateChange).toHaveBeenCalledWith(undefined)
  })

  it('shows the chosen state', () => {
    renderToolbar({ stateFilter: true, state: 'IN_PROGRESS' })

    expect(screen.getByRole('combobox').textContent).toBe('common.stateFilter.inProgress')
  })
})
