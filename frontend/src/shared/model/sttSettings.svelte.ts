import { getStt } from '@/shared/api/stt.ts'

type SttSettings = {
  model: string
  language: string
  hasKey: boolean
  enabled: boolean
}

let current = $state<SttSettings>({
  model: 'whisper-1',
  language: 'auto',
  hasKey: false,
  enabled: false,
})

async function pull() {
  try {
    const data = await getStt()
    if (data) {
      current.model = data.model || 'whisper-1'
      current.language = data.language || 'auto'
      current.hasKey = !!data.has_key
      current.enabled = !!data.enabled
    }
  } catch {
    /* Offline: recording still saves, transcription stays off. */
  }
}

void pull()

export const sttSettings = {
  get model() {
    return current.model
  },
  get language() {
    return current.language
  },
  get enabled() {
    return current.enabled
  },
  get hasKey() {
    return current.hasKey
  },
  refresh() {
    return pull()
  },
}
