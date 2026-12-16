import type { ReactNode } from 'react'
import { Button, Dialog } from 'oink-ui'
import { useI18n } from '../i18n'

interface ModalProps {
  open: boolean
  title: string
  subtitle?: string
  maxWidth?: 'sm' | 'md' | 'lg' | 'xl'
  onClose: () => void
  children: ReactNode
}

const SIZE_MAP: Record<NonNullable<ModalProps['maxWidth']>, number> = {
  sm: 380,
  md: 460,
  lg: 560,
  xl: 680,
}

export function Modal({
  open,
  title,
  subtitle,
  maxWidth = 'lg',
  onClose,
  children,
}: ModalProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      title={title}
      description={subtitle}
      size={SIZE_MAP[maxWidth]}
      closable
    >
      <div className="pt-1">{children}</div>
    </Dialog>
  )
}

interface ConfirmModalProps {
  open: boolean
  title: string
  description: string
  confirmText?: string
  danger?: boolean
  loading?: boolean
  onConfirm: () => void
  onClose: () => void
}

export function ConfirmModal({
  open,
  title,
  description,
  confirmText = '确认',
  danger = false,
  loading = false,
  onConfirm,
  onClose,
}: ConfirmModalProps) {
  const { t } = useI18n()
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next && !loading) onClose()
      }}
      role="alertdialog"
      title={title}
      description={description}
      size={420}
      closable={!loading}
      actions={
        <>
          <Button
            type="button"
            variant="soft"
            size="sm"
            onClick={onClose}
            disabled={loading}
          >
            {t('取消')}
          </Button>
          <Button
            type="button"
            variant={danger ? 'danger' : 'primary'}
            size="sm"
            loading={loading}
            onClick={onConfirm}
          >
            {t(confirmText)}
          </Button>
        </>
      }
    />
  )
}
