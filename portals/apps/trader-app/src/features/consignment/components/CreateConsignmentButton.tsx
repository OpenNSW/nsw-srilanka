import { useNavigate } from 'react-router-dom'
import { Button, Text } from '@radix-ui/themes'
import { PlusIcon } from '@radix-ui/react-icons'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog, useConfirm } from '@portals/ui'
import { Can } from '@/components/Can'
import { ROUTES } from '@/constants'
import { useMutation } from '@/hooks/useMutation'
import { createConsignment } from '@/features/consignment/service'

// The consignment list's "New Consignment" action: a button that, after a
// confirmation, creates a consignment and opens it. Shown only to a user
// granted consignment.create.
export function CreateConsignmentButton() {
  const navigate = useNavigate()
  const { t } = useTranslation()

  const { mutate: create, isPending: creating, error: createError } = useMutation(createConsignment)
  // A consignment can't be deleted once created, so the button asks first.
  const confirmCreate = useConfirm()

  // Runs from the confirmation dialog, which stays open, busy, until the
  // create ends. A failure shows under the button.
  const handleCreateConsignment = async () => {
    try {
      const response = await create()
      void navigate(ROUTES.CONSIGNMENT_DETAIL(response.id))
    } catch (error) {
      console.error('Failed to create consignment:', error)
    } finally {
      confirmCreate.close()
    }
  }

  return (
    <Can I="consignment.create">
      <div className="flex flex-col items-end gap-2">
        <Button
          onClick={() => confirmCreate.ask()}
          disabled={creating}
          loading={creating}
          // Below Radix's xs breakpoint (520px) the button shows the short
          // label; its name stays the full one.
          aria-label={creating ? undefined : t('consignments.list.create')}
        >
          <PlusIcon />
          {creating ? (
            t('consignments.list.creating')
          ) : (
            <>
              <span className="min-[520px]:hidden">{t('consignments.list.createShort')}</span>
              <span className="hidden min-[520px]:inline">{t('consignments.list.create')}</span>
            </>
          )}
        </Button>
        {createError && (
          <Text size="2" color="red">
            {t('consignments.list.error.createFailed')}
          </Text>
        )}
      </div>
      <ConfirmDialog
        {...confirmCreate.dialogProps}
        title={t('consignments.list.confirm.title')}
        description={t('consignments.list.confirm.description')}
        confirmLabel={t('consignments.list.confirm.create')}
        cancelLabel={t('consignments.list.confirm.cancel')}
        onConfirm={() => void handleCreateConsignment()}
        busy={creating}
      />
    </Can>
  )
}
