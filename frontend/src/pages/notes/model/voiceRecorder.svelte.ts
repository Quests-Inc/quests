// Запись голоса в заметке: MediaRecorder с паузой, таймер и модалка переслушивания.
// Страница только показывает состояние и зовёт методы; поток байтов и отмена живут здесь.
import { uploadAttachment } from '@/shared/api/attachments.ts'
import { forgetAudioKind } from '@/shared/api/stt.ts'
import { toast } from '@/shared/lib/toasts.svelte.ts'

/** mm:ss for the indicator and the inserted label. */
export function recClock(seconds: number) {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}

export function createVoiceRecorder(opts: {
  /** The note the take belongs to (null → nothing records). */
  selectedId: () => number | null
  /** The page's veto (sample notes are readonly). */
  blocked: () => boolean
  /** Insert the audio ref at the caret. */
  insert: (text: string) => void
  /** The note body changed: the page saves. */
  onChanged: () => void
}) {
  let recording = $state(false)
  let recPaused = $state(false)
  let recBusy = $state(false)
  let recSeconds = $state(0)
  /** The finished take in the review modal: listen again, then keep or drop. */
  let reviewRec = $state<{ url: string; blob: Blob; seconds: number } | null>(null)

  let recorder: MediaRecorder | null = null
  let recChunks: Blob[] = []
  let recTick = 0
  /** Recording stopped but not kept: the take is dropped before anything uploads. */
  let recCancel = false
  let recAccum = 0
  let recResumedAt = 0

  function stopClock() {
    window.clearInterval(recTick)
    recTick = 0
  }

  function recElapsed() {
    return recAccum + (performance.now() - recResumedAt) / 1000
  }

  function startClock() {
    stopClock()
    recAccum = 0
    recResumedAt = performance.now()
    recSeconds = 0
    recTick = window.setInterval(() => {
      if (!recPaused) recSeconds = Math.floor(recElapsed())
    }, 200)
  }

  async function start() {
    if (!opts.selectedId() || opts.blocked()) return
    if (recording || reviewRec) return // the review modal holds a take: resolve it first
    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true })
    } catch (e) {
      toast(e instanceof Error ? e.message : 'Нет доступа к микрофону', { kind: 'error' })
      return
    }
    recChunks = []
    recCancel = false
    recorder = new MediaRecorder(stream)
    recorder.ondataavailable = (event) => {
      if (event.data.size) recChunks.push(event.data)
    }
    recorder.onstop = () => {
      stopClock()
      stream.getTracks().forEach((track) => track.stop())
      recording = false
      recPaused = false
      const blob = new Blob(recChunks, { type: recorder?.mimeType || 'audio/webm' })
      recChunks = []
      if (recCancel) return
      if (!blob.size) {
        toast('Пустая запись', { kind: 'error' })
        return
      }
      // Готово never saves on its own: the review modal replays the take first.
      reviewRec = { url: URL.createObjectURL(blob), blob, seconds: Math.max(recSeconds, Math.ceil(recElapsed())) }
    }
    recorder.start()
    startClock()
    recording = true
  }

  /** «Остановить» pauses the take: the mic holds its breath, nothing is kept yet. */
  function pause() {
    if (!recording || recPaused || !recorder || recBusy) return
    recAccum = recElapsed()
    recorder.pause()
    recPaused = true
  }

  function resume() {
    if (!recording || !recPaused || !recorder || recBusy) return
    recResumedAt = performance.now()
    recorder.resume()
    recPaused = false
  }

  /** Готово: stop the take and hand it to the review modal. */
  function finish() {
    if (!recording || !recorder || recBusy) return
    if (recPaused) recorder.resume()
    recCancel = false
    recorder.stop()
  }

  /** Dropping the take: nothing was uploaded, there is nothing to clean up. */
  function cancel() {
    if (!recording || !recorder || recBusy) return
    recCancel = true
    recorder.stop()
  }

  function discard() {
    if (recBusy) return
    if (reviewRec) URL.revokeObjectURL(reviewRec.url)
    reviewRec = null
  }

  async function keep() {
    const pending = reviewRec
    if (!pending || recBusy || !opts.selectedId()) return
    recBusy = true
    try {
      const file = new File([pending.blob], `voice-${Date.now()}.webm`, { type: pending.blob.type || 'audio/webm' })
      const saved = await uploadAttachment('note', opts.selectedId()!, file)
      const id = Number(saved?.id)
      if (!Number.isFinite(id)) throw new Error('Вложение без id')
      forgetAudioKind(id)
      // Plain image syntax: the preview probes the attachment (cached HEAD) and
      // swaps the player in — no extra marker in the markdown.
      opts.insert(`\n![запись ${recClock(pending.seconds)}](attachment=${id})\n`)
      opts.onChanged()
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), { kind: 'error' })
      return // the modal stays open: the user can retry the save
    } finally {
      recBusy = false
    }
    URL.revokeObjectURL(pending.url)
    reviewRec = null
  }

  return {
    get recording() {
      return recording
    },
    get recPaused() {
      return recPaused
    },
    get recBusy() {
      return recBusy
    },
    get recSeconds() {
      return recSeconds
    },
    get reviewRec() {
      return reviewRec
    },
    start,
    pause,
    resume,
    finish,
    cancel,
    discard,
    keep,
  }
}
