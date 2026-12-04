import { expect, test } from 'bun:test'

import { renderMarkdown } from '@/shared/lib/markdown.ts'
import { parseRefHref, renderRefTextHtml } from '@/shared/lib/refs.ts'

const labels = { 'repo:5': 'Quests' }

test('repo-ссылка с путём: заголовок+путь в лейбле, путь в href', () => {
  const html = renderMarkdown('Конфиг лежит в repo=5/deploy/docker/Dockerfile', { labels })
  expect(html).toContain('href="?repo=5&amp;path=deploy%2Fdocker%2FDockerfile"')
  expect(html).toContain('Quests/deploy/docker/Dockerfile')
  // Репа без пути ведёт себя как раньше, plain-text путь не рассыпается
  expect(renderMarkdown('Открыть repo=5', { labels })).toContain('href="?repo=5"')
  expect(renderMarkdown('не ссылка: repo=/', { labels })).not.toContain('href="?repo=')
})

test('parseRefHref возвращает путь репозитория и не путает его с фрагментом заметки', () => {
  expect(parseRefHref('?repo=5&path=deploy%2Fdocker')).toEqual({ kind: 'repo', id: 5, path: 'deploy/docker' })
  expect(parseRefHref('?repo=5')).toEqual({ kind: 'repo', id: 5 })
  expect(parseRefHref('?note=12#light')).toEqual({ kind: 'note', id: 12, fragment: 'light' })
})

test('RefText в заголовках рендерит файловую ссылку тем же образом', () => {
  const html = renderRefTextHtml('Правка repo=5/go.mod в ветке', { labels })
  expect(html).toContain('>Quests/go.mod</a>')
  expect(html).toContain('href="?repo=5&amp;path=go.mod"')
})
