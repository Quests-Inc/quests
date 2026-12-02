import { getLocalModels, saveLocalModels } from '@/shared/api/models.ts'

const empty = { punct: [] as string[], lines: [] as string[], emphasis: [] as string[] }

function shelf() {
  let punct = $state('')
  let lines = $state('')
  let emphasis = $state('')
  let installed = $state(empty)
  let error = $state('')
  let ready = false

  async function load() {
    try {
      const data = await getLocalModels()
      punct = data.selected?.punct || ''
      lines = data.selected?.lines || ''
      emphasis = data.selected?.emphasis || ''
      installed = {
        punct: data.installed?.punct || [],
        lines: data.installed?.lines || [],
        emphasis: data.installed?.emphasis || [],
      }
      error = ''
      ready = true
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  async function save() {
    if (!ready) return
    try {
      const data = await saveLocalModels({ punct, lines, emphasis })
      punct = data.selected?.punct || ''
      lines = data.selected?.lines || ''
      emphasis = data.selected?.emphasis || ''
      error = ''
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  return {
    get punct() {
      return punct
    },
    set punct(v: string) {
      punct = v
    },
    get lines() {
      return lines
    },
    set lines(v: string) {
      lines = v
    },
    get emphasis() {
      return emphasis
    },
    set emphasis(v: string) {
      emphasis = v
    },
    get installed() {
      return installed
    },
    get error() {
      return error
    },
    load,
    save,
  }
}

export const localModels = shelf()
