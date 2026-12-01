/** Как вставить уже загруженное вложение в текст заметки. */
export function attachmentInsert(a: {
  id: number
  filename?: string
  content_type_detected?: string
  content_type_declared?: string
}) {
  const name = (a.filename || `вложение ${a.id}`).replace(/[[\]]/g, '')
  const mime = (a.content_type_detected || a.content_type_declared || '').split(';')[0].trim().toLowerCase()
  if (mime.startsWith('image/')) return `\n![${name}](attachment=${a.id})\n`
  if (mime.startsWith('audio/')) return `\n![${name}](attachment=${a.id} "audio")\n`
  return `attachment=${a.id} `
}
