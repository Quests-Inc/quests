import { expect, test } from 'bun:test'

import { renderMarkdown, foreignValueRefs } from '@/shared/lib/markdown.ts'
import { parseRefHref } from '@/shared/lib/refs.ts'

const opts = { labels: { 'note:123': 'Другое название' }, values: { str: '<unsafe>' } }
function dom(source: string) {
  const root = document.createElement('div')
  root.innerHTML = renderMarkdown(source, opts)
  return root
}
test('authored captions, formatting and fragment destinations survive without nested links', () => {
  const root = dom('[нужной **формулировкой**](?note=123#light) и [note=123](?quest=8)')
  const links = root.querySelectorAll('a')
  expect(links).toHaveLength(2)
  expect(links[0].getAttribute('href')).toBe('?note=123#light')
  expect(links[0].textContent).toBe('нужной формулировкой')
  expect(links[0].querySelector('strong')?.textContent).toBe('формулировкой')
  expect(links[0].hasAttribute('data-ref-caption')).toBe(true)
  expect(links[1].textContent).toBe('note=123')
  expect(links[1].getAttribute('href')).toBe('?quest=8')
})
test('normal URLs, autolinks, reference-style destinations and titles stay intact', () => {
  const root = dom(
    '[сайт](https://example.com/?note=123 "note=123")\n\nhttps://example.com/?note=123\n\n[название][ref]\n\n[ref]: ?note=123'
  )
  const links = root.querySelectorAll('a')
  expect(links).toHaveLength(3)
  expect(links[0].getAttribute('href')).toBe('https://example.com/?note=123')
  expect(links[1].getAttribute('href')).toBe('https://example.com/?note=123')
  expect(links[2].getAttribute('href')).toBe('?note=123')
})
test('all Markdown code forms exclude entity links, values, scripts and images', () => {
  const literal = 'note=123 {{str}} script=2{1*2} ![x](?attachment=3)'
  for (const source of [
    '~~~txt\n' + literal + '\n~~~',
    '````txt\n' + literal + '\n````',
    '    ' + literal,
    '``' + literal + '``',
    '<pre>' + literal + '</pre>',
  ]) {
    const root = dom(source)
    expect(root.querySelector('a')).toBeNull()
    expect(root.querySelector('img')).toBeNull()
    expect(root.querySelector('.md-value')).toBeNull()
    expect(root.textContent).toContain(literal)
  }
  expect(foreignValueRefs('~~~\n{{note=123.str}}\n~~~\n\n{{note=8.dex}}')).toEqual([
    { key: 'note=8.dex', kind: 'note', id: 8, name: 'dex' },
  ])
})
test('canonical and legacy attachment destinations render the same media', () => {
  for (const query of ['', '?']) {
    const root = dom(`![подпись|center](${query}attachment=3)\n\n![голос](${query}attachment=4 "audio")`)
    const images = root.querySelectorAll('img')
    expect(images).toHaveLength(2)
    expect(images[0].getAttribute('src')).toBe('/api/attachments/3/image')
    expect(images[0].classList.contains('md-img--center')).toBe(true)
    expect(images[1].getAttribute('data-md-audio')).toBe('1')
  }
})
test('resolved labels and values are literal text, never Markdown or HTML', () => {
  const root = document.createElement('div')
  root.innerHTML = renderMarkdown('note=123 {{str}}', {
    labels: { 'note:123': '[click](https://evil) <img src=x>' },
    values: { str: '<script>bad</script>' },
  })
  expect(root.querySelectorAll('a')).toHaveLength(1)
  expect(root.querySelector('img')).toBeNull()
  expect(root.querySelector('script')).toBeNull()
  expect(root.querySelector('.md-value')?.textContent).toBe('<script>bad</script>')
})

test('external query parameters never become in-app entity navigation', () => {
  expect(parseRefHref('https://example.com/?note=123')).toBeNull()
  expect(parseRefHref('//example.com/?note=123')).toBeNull()
  expect(parseRefHref('?note=123')).toEqual({ kind: 'note', id: 123 })
})
