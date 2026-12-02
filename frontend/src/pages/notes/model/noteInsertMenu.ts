import { uploadAttachment } from '@/shared/api/attachments.ts'
import { toast } from '@/shared/lib/toasts.svelte.ts'

import { attachmentInsert } from './attachmentInsert.ts'

type Row = {
  id: number
  filename?: string
  owner_type?: string
  owner_id?: number
  content_type_detected?: string
  content_type_declared?: string
}

export function noteInsertItems(opts: {
  selection: boolean
  recording: boolean
  busy: boolean
  ready: boolean
  files: { id: number; filename?: string }[]
  linkKinds: readonly (readonly [string, string])[]
}) {
  const fileItems = opts.files.map((a) => ({ id: `rec-att-${a.id}`, label: a.filename || `вложение ${a.id}` }))
  return [
    ...(opts.selection
      ? [
          { id: 'sum', label: 'Суммаризировать' },
          { id: 'facts', label: 'Извлечь факты' },
          {
            id: 'mark',
            label: 'Разметка',
            children: [
              { id: 'marks', label: 'Метки строк' },
              { id: 'keys', label: 'Ключевые слова' },
              { id: 'code', label: 'Код в тексте' },
              { id: 'mark-sep', sep: true },
              { id: 'all', label: 'Всё' },
            ],
          },
          { id: 'text-sep', sep: true },
        ]
      : []),
    {
      id: 'table',
      label: 'Таблица',
      children: [
        { id: 'table-top', label: 'Шапка сверху', grid: 10 },
        { id: 'table-left', label: 'Шапка слева', grid: 10 },
        { id: 'table-both', label: 'Шапка с обеих сторон', grid: 10 },
        { id: 'table-none', label: 'Без шапки', grid: 10 },
      ],
    },
    {
      id: 'math',
      label: 'Формула',
      children: [
        { id: 'math-inline', label: 'В строке' },
        { id: 'math-block', label: 'Блоком' },
      ],
    },
    { id: 'link', label: 'Ссылка', children: opts.linkKinds.map(([kind, label]) => ({ id: `link-${kind}`, label })) },
    {
      id: 'rec',
      label: 'Запись',
      disabled: opts.busy || !opts.ready,
      children: [
        {
          id: 'rec-start',
          label: opts.recording ? 'Завершить запись' : 'Записать',
          disabled: opts.busy || !opts.ready,
        },
        {
          id: 'rec-attach',
          label: 'Вставить вложение',
          disabled: fileItems.length === 0,
          children: fileItems,
          search: fileItems,
        },
        { id: 'rec-file', label: 'Вставить файл', disabled: opts.busy || !opts.ready },
      ],
    },
  ]
}

export function noteFiles(rows: Row[], noteId: number | null) {
  return rows.filter((a) => a.owner_type === 'note' && Number(a.owner_id) === noteId)
}

/** Пункт меню вставки. true — пункт узнан. */
export function applyNoteInsert(id: string, insert: (text: string, caretAt?: number) => void): boolean {
  const table = /^table-(top|left|both|none)-(\d+)x(\d+)$/.exec(id)
  const link = /^link-(quest|step|questline|note|attachment|template|script|event)$/.exec(id)
  if (table) {
    insert(tableScaffold(table[1] as 'top' | 'left' | 'both' | 'none', Number(table[2]), Number(table[3])))
    return true
  }
  if (id === 'math-inline') {
    insert('$$', 1)
    return true
  }
  if (id === 'math-block') {
    insert('\n$$\n\n$$\n', 4)
    return true
  }
  if (link) {
    insert(`@${link[1]}=`)
    return true
  }
  return false
}

export async function insertUploadedFile(noteId: number, file: File, insert: (text: string) => void) {
  const saved = await uploadAttachment('note', noteId, file)
  insert(attachmentInsert(saved))
}

export function insertExisting(row: Row, insert: (text: string) => void) {
  insert(attachmentInsert(row))
}

function tableScaffold(side: 'top' | 'left' | 'both' | 'none', cols: number, rows: number) {
  const mark = side === 'top' ? '' : `<!-- table: ${side} -->\n`
  const cell = (r: number, c: number) =>
    ((side === 'top' || side === 'both') && r === 0) || ((side === 'left' || side === 'both') && c === 0) ? ' ' : ' '
  const line = (r: number) => `| ${Array.from({ length: cols }, (_, c) => cell(r, c)).join(' | ')} |`
  const body = [
    line(0),
    `| ${Array.from({ length: cols }, () => '---').join(' | ')} |`,
    ...Array.from({ length: rows - 1 }, (_, i) => line(i + 1)),
  ]
  return `\n${mark}${body.join('\n')}\n`
}

function toastInsertError(e: unknown) {
  toast(e instanceof Error ? e.message : String(e), { kind: 'error' })
}

export async function onPickedNoteFile(
  event: Event,
  noteId: number | null,
  blocked: boolean,
  insert: (text: string) => void,
  changed: () => void
) {
  const input = event.currentTarget
  if (!(input instanceof HTMLInputElement) || !noteId) return
  const file = input.files?.[0]
  input.value = ''
  if (!file || blocked) return
  try {
    await insertUploadedFile(noteId, file, insert)
    changed()
  } catch (e) {
    toastInsertError(e)
  }
}
