// Общий список квестов. Оболочка записывает его после загрузки; журнал, карта, заметки и вложения читают отсюда.
// Серверная копия и то, что на экране, разделены: правку и удаление видно сразу, а пришедший следом
// устаревший список не затирает то, что пользователь уже сделал, и не возвращает спрятанный квест.
import type { QuestRead } from '@/shared/api/journal.gen'

export const questCatalog = $state({ list: [] as QuestRead[] })

type QuestPatch = Partial<QuestRead>

let serverList: QuestRead[] = []
/** pending — запрос ещё идёт; confirmed — сервер принял, но свежий список может ещё содержать квест. */
const hidden = new Map<number, 'pending' | 'confirmed'>()
const layers = new Map<number, { token: number; patch: QuestPatch }[]>()
let tokenSeq = 1

function publish() {
  const list: QuestRead[] = []
  for (const quest of serverList) {
    if (hidden.has(quest.id)) continue
    const stack = layers.get(quest.id)
    list.push(stack?.length ? Object.assign({}, quest, ...stack.map((layer) => layer.patch)) : quest)
  }
  questCatalog.list = list
}

/** Список как его отдал сервер, без местных правок. Срезы сливаются сюда, а не в экранный список. */
export function serverQuests(): QuestRead[] {
  return serverList
}

export function setQuests(list: QuestRead[]) {
  serverList = list
  for (const [id, state] of hidden) {
    if (state === 'confirmed' && !list.some((quest) => quest.id === id)) hidden.delete(id)
  }
  publish()
}

/** Заменить карточку с тем же id. false — такого id нет, новая карточка не добавляется. */
export function replaceQuest(quest: { id: number }) {
  if (!serverList.some((q) => q.id === quest.id)) return false
  serverList = serverList.map((q) => (q.id === quest.id ? (quest as QuestRead) : q))
  publish()
  return true
}

export function clearQuests() {
  serverList = []
  hidden.clear()
  layers.clear()
  questCatalog.list = []
}

/** Спрятать квест сразу. Карточка остаётся в серверной копии, чтобы ошибка вернула её на место. */
export function hideQuest(id: number) {
  if (!serverList.some((quest) => quest.id === id)) return false
  hidden.set(id, 'pending')
  layers.delete(id)
  publish()
  return true
}

/** Сервер принял удаление: прятать, пока очередная загрузка не придёт уже без этого квеста. */
export function confirmQuestHidden(id: number) {
  if (!hidden.has(id) && !serverList.some((quest) => quest.id === id)) return
  hidden.set(id, 'confirmed')
  layers.delete(id)
  publish()
}

/** Перестать прятать: отмена удаления или «Отменить» в тосте. */
export function showQuest(id: number) {
  if (!hidden.delete(id)) return
  publish()
}

/** Наложить поля поверх карточки. Слой снимается по token, более поздний перекрывает ранний. */
export function pushQuestPatch(id: number, patch: QuestPatch) {
  const token = tokenSeq++
  const stack = layers.get(id) ?? []
  stack.push({ token, patch })
  layers.set(id, stack)
  publish()
  return token
}

export function dropQuestPatch(id: number, token: number) {
  const stack = layers.get(id)
  if (!stack) return
  const next = stack.filter((layer) => layer.token !== token)
  if (next.length) layers.set(id, next)
  else layers.delete(id)
  publish()
}
