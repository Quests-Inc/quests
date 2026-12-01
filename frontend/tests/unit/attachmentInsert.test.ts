import { describe, expect, test } from 'bun:test'

import { attachmentInsert } from '../../src/pages/notes/model/attachmentInsert.ts'

describe('attachmentInsert', () => {
  test('картинка становится markdown-картинкой', () => {
    expect(attachmentInsert({ id: 4, filename: 'кадр.png', content_type_detected: 'image/png' })).toBe(
      '\n![кадр.png](attachment=4)\n'
    )
  })

  test('звук помечается как audio, прочее — короткой ссылкой', () => {
    expect(attachmentInsert({ id: 5, filename: 'голос.webm', content_type_declared: 'audio/webm' })).toBe(
      '\n![голос.webm](attachment=5 "audio")\n'
    )
    expect(attachmentInsert({ id: 6, filename: 'заметка.md' })).toBe('attachment=6 ')
  })
})
