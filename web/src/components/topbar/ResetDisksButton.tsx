import { useState } from 'react'
import { resetAllDisks } from '../../nodeActions'
import { ConfirmDialog } from '../ConfirmDialog'

/** "Tüm diskleri sıfırla": lab durmuşken tüm düğümlerin kalıcı disklerini siler. */
export function ResetDisksButton({ disabled, variant = 'bar' }: { disabled: boolean; variant?: 'bar' | 'panel' }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button
        type="button"
        className={variant === 'panel' ? 'btn btn-sm' : 'btn tb-reset'}
        disabled={disabled}
        onClick={() => setOpen(true)}
        aria-label="Tüm diskleri sıfırla"
        title={disabled ? 'Tüm diskleri sıfırlamak için labı durdurun' : 'Tüm düğümlerin kalıcı disklerini sıfırla'}
      >
        {variant === 'panel' ? (
          'Tüm diskleri sıfırla'
        ) : (
          <>
            <span aria-hidden="true">⟲</span>
            <span className="tb-reset-text"> Diskler</span>
          </>
        )}
      </button>
      {open && (
        <ConfirmDialog title="Tüm diskleri sıfırla" confirmLabel="Hepsini sıfırla" danger onConfirm={resetAllDisks} onClose={() => setOpen(false)}>
          <p>Bu labdaki tüm düğümlerin kalıcı diskleri ve snapshot'ları silinecek; cihazlar sonraki başlatmada imajdan temiz başlar. Bu işlem geri alınamaz.</p>
        </ConfirmDialog>
      )}
    </>
  )
}
