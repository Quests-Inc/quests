// Операции над вложением на странице «Вложения»: версии, комментарий, скрытие, удаление.
// Каждая мутация выполняется под `busyId`, затем индекс и версии открытой карточки перечитываются.
import { ownerKind } from '@/entities/attachment'
import { RevisionConfirmError, type RevisionConfirmPayload } from '@/shared/api/attachments'
import type { RevisionRead } from '@/shared/api/knowledge.gen.ts'
import { dismissToast, toast, toastDone, toastProgress } from '@/shared/lib/toasts.svelte.ts'

type Att = { id: number; owner_id: number; hidden?: boolean; comment?: string; filename?: string } & Record<
  string,
  unknown
>
type Pending = { att: Att; revision: number | null }
type RevConfirm = { att: Att; file: File; info: RevisionConfirmPayload }
const messageOf = (e: unknown) => (e as { message?: string })?.message || String(e)

export function createAttachmentOps(deps: {
  selected: () => Att | null
  selectedId: () => number | null
  onSelect: (id: number | null) => void
  onChanged: () => void
  api: {
    listRevisions: (kind: string, ownerId: number, id: number) => Promise<{ revisions?: RevisionRead[] } | undefined>
    setHidden: (kind: string, ownerId: number, id: number, hidden: boolean) => Promise<unknown>
    setCurrent: (kind: string, ownerId: number, id: number, revision: number) => Promise<unknown>
    updateComment: (kind: string, ownerId: number, id: number, comment: string) => Promise<unknown>
    remove: (kind: string, ownerId: number, id: number) => Promise<unknown>
    removeRevision: (kind: string, ownerId: number, id: number, revision: number) => Promise<unknown>
    pruneRevisions: (kind: string, ownerId: number, id: number) => Promise<{ deleted: number }>
    uploadRevision: (
      kind: string,
      ownerId: number,
      id: number,
      file: File,
      comment?: string,
      opts?: { confirm?: boolean; onProgress?: (pct: number | null) => void }
    ) => Promise<unknown>
  }
}) {
  let busyId = $state<number | null>(null)
  let commentDraft = $state('')
  let commentFor: number | null = null
  let revs = $state<RevisionRead[]>([])
  let revsFor: number | null = null
  let revsBusy = $state(false)
  let pending = $state<Pending | null>(null)
  let deleteBusy = $state(false)
  let prunePending = $state<Att | null>(null)
  let pruneBusy = $state(false)
  let revConfirm = $state<RevConfirm | null>(null)
  let revConfirmBusy = $state(false)
  let versionFor: Att | null = null

  const fail = (e: unknown) => toast(messageOf(e), { kind: 'error' })

  async function loadRevs(a: Att) {
    revsBusy = true
    try {
      const data = await deps.api.listRevisions(ownerKind(a), a.owner_id, a.id)
      if (revsFor === a.id) revs = (data?.revisions || []).slice().reverse()
    } catch (e) {
      fail(e)
    } finally {
      revsBusy = false
    }
  }

  /** Комментарий и версии следуют за выбранной карточкой; версии грузятся лениво. */
  function follow() {
    const a = deps.selected()
    if (!a) {
      commentFor = null
      revsFor = null
      revs = []
      return
    }
    if (commentFor !== a.id) {
      commentFor = a.id
      commentDraft = (a.comment as string) || ''
    }
    if (revsFor !== a.id) {
      revsFor = a.id
      void loadRevs(a)
    }
  }
  $effect(follow)

  async function run(a: Att, fn: () => Promise<unknown>, okMessage?: string) {
    busyId = a.id
    try {
      await fn()
      if (okMessage) toast(okMessage, { kind: 'success', ttl: 1800 })
      deps.onChanged()
      if (deps.selectedId() === a.id) await loadRevs(a)
    } catch (e) {
      fail(e)
    } finally {
      busyId = null
    }
  }

  const toggleHidden = (a: Att) =>
    run(
      a,
      () => deps.api.setHidden(ownerKind(a), a.owner_id, a.id, !a.hidden),
      a.hidden ? 'Вложение возвращено' : 'Вложение скрыто'
    )
  const makeCurrent = (a: Att, revision: number) =>
    run(a, () => deps.api.setCurrent(ownerKind(a), a.owner_id, a.id, revision), `Версия ${revision} — текущая`)
  function saveComment(a: Att) {
    const next = commentDraft.trim()
    if (next === (a.comment || '')) return
    return run(a, () => deps.api.updateComment(ownerKind(a), a.owner_id, a.id, next))
  }

  async function confirmDelete() {
    const p = pending
    if (!p) return
    deleteBusy = true
    try {
      const { att, revision } = p
      const kind = ownerKind(att)
      if (revision == null) {
        await deps.api.remove(kind, att.owner_id, att.id)
        if (deps.selectedId() === att.id) deps.onSelect(null)
        toast('Вложение удалено', { kind: 'success', ttl: 1800 })
      } else {
        await deps.api.removeRevision(kind, att.owner_id, att.id, revision)
        toast(`Версия ${revision} удалена`, { kind: 'success', ttl: 1800 })
        if (deps.selectedId() === att.id) await loadRevs(att)
      }
      deps.onChanged()
    } catch (e) {
      fail(e)
    } finally {
      deleteBusy = false
      pending = null
    }
  }

  /** Запомнить вложение, для которого сейчас выбирают файл новой версии. */
  function expectVersion(a: Att): void {
    versionFor = a
  }

  function handleUploadResult(tid: string, res: unknown) {
    const r = res as { duplicate?: boolean; duplicate_revision?: number; switched?: boolean } | null
    if (r?.duplicate) {
      if (r.switched) {
        toastDone(tid, `Такой файл уже есть (v${r.duplicate_revision}) — переключено на него`, 'info')
      } else {
        toastDone(tid, `Файл полностью совпадает с текущей версией (v${r.duplicate_revision})`, 'info')
      }
      return
    }
    toastDone(tid, 'Новая версия загружена', 'success')
  }

  function preflightRevision(a: Att, file: File): RevisionConfirmPayload | null {
    const curSize = Number(a.size_bytes ?? 0)
    const newSize = file.size
    const curMime = String(a.content_type_detected ?? '')
      .split(';')[0]
      .trim()
      .toLowerCase()
    const newMime = String(file.type ?? '')
      .split(';')[0]
      .trim()
      .toLowerCase()
    const reasons: string[] = []
    let ratio = 0
    if (curSize > 0 && newSize > 0) {
      if (newSize > curSize * 3) {
        reasons.push('size_ratio')
        ratio = Math.round((newSize / curSize) * 10) / 10
      } else if (curSize > newSize * 3) {
        reasons.push('size_ratio')
        ratio = Math.round((curSize / newSize) * 10) / 10
      }
    }
    if (curMime && newMime && curMime !== newMime) {
      reasons.push('mime_changed')
    }
    if (reasons.length === 0) return null
    return {
      detail: 'новая версия сильно отличается от текущей — подтвердите загрузку',
      confirmation_required: true,
      reasons,
      current_size: curSize,
      new_size: newSize,
      current_mime: String(a.content_type_detected ?? ''),
      new_mime: file.type,
      size_ratio: ratio,
    }
  }

  function formatRevConfirm(info: RevisionConfirmPayload): string {
    const fmt = (n: number) => {
      if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} МБ`
      if (n >= 1024) return `${Math.round(n / 1024)} КБ`
      return `${n} Б`
    }
    const parts: string[] = []
    if (info.reasons?.includes('size_ratio')) {
      parts.push(`размер изменился в ${info.size_ratio || '>3'}× (${fmt(info.current_size)} → ${fmt(info.new_size)})`)
    }
    if (info.reasons?.includes('mime_changed')) {
      parts.push(`тип файла сменился (${info.current_mime || '—'} → ${info.new_mime || '—'})`)
    }
    return `Загружаемая версия подозрительна: ${parts.join('; ')}. Всё равно загрузить её как новую версию?`
  }

  async function doUploadVersion(a: Att, file: File, confirm: boolean) {
    if (!confirm) {
      const warn = preflightRevision(a, file)
      if (warn) {
        revConfirm = { att: a, file, info: warn }
        return false
      }
    }
    const tid = `upload-rev-${a.id}`
    const label = file.name || 'файл'
    toastProgress(tid, `Загрузка «${label}»… 0%`, 0)
    busyId = a.id
    try {
      const res = await deps.api.uploadRevision(ownerKind(a), a.owner_id, a.id, file, '', {
        ...(confirm ? { confirm: true } : {}),
        onProgress: (pct) => {
          if (pct === null) toastProgress(tid, `Проверка и сохранение «${label}»…`, null)
          else toastProgress(tid, `Загрузка «${label}»… ${pct}%`, pct)
        },
      })
      handleUploadResult(tid, res)
      deps.onChanged()
      if (deps.selectedId() === a.id) await loadRevs(a)
      return true
    } catch (e) {
      if (e instanceof RevisionConfirmError && !confirm) {
        dismissToast(tid)
        revConfirm = { att: a, file, info: e.payload }
        return false
      }
      toastDone(tid, messageOf(e), 'error')
      return false
    } finally {
      busyId = null
    }
  }

  async function uploadVersion(file: File | undefined) {
    const a = versionFor
    versionFor = null
    if (!file || !a) return
    await doUploadVersion(a, file, false)
  }

  async function confirmSuspiciousVersion() {
    const c = revConfirm
    if (!c) return
    revConfirmBusy = true
    try {
      await doUploadVersion(c.att, c.file, true)
    } finally {
      revConfirmBusy = false
      revConfirm = null
    }
  }

  async function confirmPrune() {
    const a = prunePending
    if (!a) return
    pruneBusy = true
    try {
      const res = await deps.api.pruneRevisions(ownerKind(a), a.owner_id, a.id)
      const n = res?.deleted ?? 0
      toast(n > 0 ? `Удалено старых версий: ${n}` : 'Старых версий нет', { kind: 'success', ttl: 2000 })
      if (deps.selectedId() === a.id) await loadRevs(a)
      deps.onChanged()
    } catch (e) {
      fail(e)
    } finally {
      pruneBusy = false
      prunePending = null
    }
  }

  return {
    get busyId() {
      return busyId
    },
    get commentDraft() {
      return commentDraft
    },
    set commentDraft(v: string) {
      commentDraft = v
    },
    get revs() {
      return revs
    },
    get revsBusy() {
      return revsBusy
    },
    get pending() {
      return pending
    },
    set pending(v: Pending | null) {
      pending = v
    },
    get deleteBusy() {
      return deleteBusy
    },
    get prunePending() {
      return prunePending
    },
    set prunePending(v: Att | null) {
      prunePending = v
    },
    get pruneBusy() {
      return pruneBusy
    },
    get revConfirm() {
      return revConfirm
    },
    set revConfirm(v: RevConfirm | null) {
      revConfirm = v
    },
    get revConfirmBusy() {
      return revConfirmBusy
    },
    toggleHidden,
    makeCurrent,
    saveComment,
    confirmDelete,
    confirmPrune,
    confirmSuspiciousVersion,
    formatRevConfirm,
    expectVersion,
    uploadVersion,
  }
}
