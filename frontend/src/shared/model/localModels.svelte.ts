import { getLocalModels } from '@/shared/api/models.ts'

const empty = { punct: [] as string[], lines: [] as string[], emphasis: [] as string[] }

function shelf() {
  let punct = $state('')
  let lines = $state('')
  let emphasis = $state('')
  let installed = $state(empty)
  let error = $state('')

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
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  return {
    get punct() {
      return punct
    },
    get lines() {
      return lines
    },
    get emphasis() {
      return emphasis
    },
    get installed() {
      return installed
    },
    get error() {
      return error
    },
    load,
  }
}

export const localModels = shelf()
