import { Theme } from '@radix-ui/themes'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CreateConsignmentButton } from '@/features/consignment/components/CreateConsignmentButton'
import { createConsignment } from '@/features/consignment/service'
import type { ConsignmentDetail } from '@/features/consignment/types'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

const mockNavigate = vi.hoisted(() => vi.fn())
const auth = vi.hoisted(() => ({ scope: '' }))

vi.mock('@/features/consignment/service', () => ({ createConsignment: vi.fn() }))
// The button shows only to a user granted consignment:write.
vi.mock('react-oidc-context', () => ({
  useAuth: () => ({ user: { scope: auth.scope } }),
}))
vi.mock('react-router-dom', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router-dom')>()),
  useNavigate: () => mockNavigate,
}))
// The keys are the text: what each test checks is which message shows, not its wording.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

const mockCreate = vi.mocked(createConsignment)

function renderButton() {
  render(
    <Theme>
      <MemoryRouter>
        <CreateConsignmentButton />
      </MemoryRouter>
    </Theme>,
  )
}

describe('CreateConsignmentButton', () => {
  beforeEach(() => {
    auth.scope = 'openid consignment:read consignment:write'
  })

  afterEach(() => {
    mockCreate.mockReset()
    mockNavigate.mockReset()
    vi.restoreAllMocks()
  })

  it('asks before creating a consignment, and opens it once created', async () => {
    mockCreate.mockResolvedValue({ id: 'CN-9' } as ConsignmentDetail)
    renderButton()

    fireEvent.click(screen.getByRole('button', { name: 'consignments.list.create' }))

    const dialog = screen.getByRole('alertdialog', { name: 'consignments.list.confirm.title' })
    expect(mockCreate).not.toHaveBeenCalled()

    fireEvent.click(within(dialog).getByRole('button', { name: 'consignments.list.confirm.create' }))

    await waitFor(() => expect(mockNavigate).toHaveBeenCalledWith('/consignments/CN-9'))
    expect(mockCreate).toHaveBeenCalledTimes(1)
  })

  it('creates nothing when the user cancels', async () => {
    renderButton()

    fireEvent.click(screen.getByRole('button', { name: 'consignments.list.create' }))
    fireEvent.click(
      within(screen.getByRole('alertdialog')).getByRole('button', { name: 'consignments.list.confirm.cancel' }),
    )

    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(mockCreate).not.toHaveBeenCalled()
  })

  it('closes the dialog and says so when the create fails', async () => {
    mockCreate.mockRejectedValue(new Error('offline'))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    renderButton()

    fireEvent.click(screen.getByRole('button', { name: 'consignments.list.create' }))
    fireEvent.click(
      within(screen.getByRole('alertdialog')).getByRole('button', { name: 'consignments.list.confirm.create' }),
    )

    expect(await screen.findByText('consignments.list.error.createFailed')).toBeTruthy()
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(mockNavigate).not.toHaveBeenCalled()
  })

  it('is not shown to a user who may not create consignments', () => {
    auth.scope = 'openid consignment:read'
    renderButton()

    expect(screen.queryByRole('button')).toBeNull()
  })
})
