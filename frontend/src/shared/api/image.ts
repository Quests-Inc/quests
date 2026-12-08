export async function getAttachmentImageBlob(path: string): Promise<Blob> {
  const response = await fetch(path, { credentials: 'same-origin' })
  if (!response.ok) throw new Error(`Image HTTP ${response.status}`)
  return response.blob()
}
