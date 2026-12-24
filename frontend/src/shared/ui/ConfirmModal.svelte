<script lang="ts">
  import ModalShell from './ModalShell.svelte'
  import ModalHead from './ModalHead.svelte'
  import ModalFoot from './ModalFoot.svelte'

  let {
    open = false,
    title = 'Подтверждение',
    message = '',
    confirmLabel = 'Удалить',
    confirmIcon = 'delete',
    confirmVariant = 'danger-solid',
    cancelLabel = 'Отмена',
    busy = false,
    zIndex = 60,
    onConfirm = () => {},
    onCancel = () => {},
  }: {
    open?: boolean
    title?: string
    message?: string
    confirmLabel?: string
    confirmIcon?: string
    confirmVariant?: 'accent' | 'danger-solid'
    cancelLabel?: string
    busy?: boolean
    zIndex?: number
    onConfirm?: () => void
    onCancel?: () => void
  } = $props()
</script>

<ModalShell {open} onClose={onCancel} labelledby="confirm-modal-title" {zIndex} maxWidth="24rem" closeDisabled={busy}>
  <ModalHead id="confirm-modal-title" {title} onClose={onCancel} closeDisabled={busy} />
  <div class="modal__body">
    <p class="modal__text">{message}</p>
    <ModalFoot
      onCancel={onCancel}
      {cancelLabel}
      submitLabel={confirmLabel}
      submitIcon={confirmIcon}
      submitVariant={confirmVariant}
      onSubmit={onConfirm}
      {busy}
    />
  </div>
</ModalShell>
