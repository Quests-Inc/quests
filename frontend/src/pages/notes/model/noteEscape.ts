/** Esc в списке заметок, как в журнале: сначала снять выделение, потом закрыть открытую.
 *  `taken` — клавишу уже забрали «Текст» или «Оба» (редактор → просмотр), поиск, меню или модалка. */
export function noteListEscape(input: {
  taken: boolean
  typing: boolean
  overlay: boolean
  multi: number
  open: boolean
}): 'ignore' | 'clear-multi' | 'close' {
  if (input.taken || input.typing || input.overlay) return 'ignore'
  if (input.multi > 0) return 'clear-multi'
  if (input.open) return 'close'
  return 'ignore'
}

/** Клавиша списка: в поле, меню и модалке её забирают раньше, «Текст» и «Оба» — тоже. */
export function noteEscapeHotkey(opts: {
  multi: () => number
  open: () => boolean
  clearMulti: () => void
  close: () => void
}) {
  const action = () =>
    noteListEscape({ taken: false, typing: false, overlay: false, multi: opts.multi(), open: opts.open() })
  return {
    id: 'clear-note-selection',
    group: 'Список',
    label: 'Снять выделение заметок, затем закрыть заметку',
    keys: 'Esc',
    codes: ['Escape'],
    when: () => action() !== 'ignore',
    run: () => {
      const next = action()
      if (next === 'clear-multi') opts.clearMulti()
      else if (next === 'close') opts.close()
      else return false
    },
  }
}
