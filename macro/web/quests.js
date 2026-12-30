// Вкладка «Квесты». Как собрать её из готовых частей, написано в chores.js.
const questGivers = [
  ['polar', 'Полярный медведь', 'polar-bear'], ['black', 'Чёрный медведь', 'black-bear'], ['bucko', 'Бако', 'bucko-bee'],
  ['riley', 'Райли', 'riley-bee'], ['brown', 'Бурый медведь', 'brown-bear'], ['honey', 'Медовая пчела', 'honey-bee'],
]
const questFoes = {'Rhino Beetles': 'жуков-носорогов', Ladybugs: 'божьих коровок', Scorpions: 'скорпионов', Mantis: 'богомолов', Spider: 'паука', Werewolf: 'оборотня', All: 'разных мобов'}
const questColor = {red: 'Красная пыльца', blue: 'Синяя пыльца', white: 'Белая пыльца'}
const questFood = {Blueberry: 'черникой', Strawberry: 'клубникой'}

const putQuests = patch => save({quests: {...cfg.quests, ...patch}})

// Задание по-русски. Чего макрос не понял, показывает как в игре.
const questSay = t => ({
  gather: () => questColor[t.what] || 'Пыльца: ' + t.what, kill: () => 'Убить ' + (questFoes[t.what] || t.what), ants: () => 'Убить муравьёв',
  boost: () => t.what === 'blue' ? 'Включить синий бустер' : 'Включить красный бустер', feed: () => `Покормить пчёл ${questFood[t.what]}${t.n ? ', ' + t.n : ''}`,
}[t.do] || (() => t.text || 'Не прочиталось'))()

// questAlone: такое задание макрос сам не выполнит.
const questAlone = (t, s) => !t.done && (!t.do || t.do === 'kill' && !cfg.quests.mobs || ['ants', 'boost'].includes(t.do) && !s.hands.includes(t.do))

function questRow([id, name, img], s) {
  const p = cfg.quests, on = p.givers.includes(id), q = s.quests[id], at = s.wait[id]
  const row = {key: 'quest ' + id, img, name, on, put: v => putQuests({givers: v ? [...p.givers, id] : p.givers.filter(x => x !== id)})}
  if (!on) return thing(row)
  if (!q) return thing({...row, note: at ? 'Новый квест позже' : s.read ? 'Схожу за квестом' : 'Посмотрю журнал после запуска', at})
  const left = q.tasks.filter(t => !t.done)
  return thing({
    ...row, note: left.length || !at ? q.name : q.name + ', сдам позже', now: s.giver === id, at: left.length ? 0 : at, ready: 'Иду сдавать', done: q.tasks.reduce((n, t) => n + (t.done ? 1 : t.part), 0) / q.tasks.length,
    right: left.length ? `${q.tasks.length - left.length} из ${q.tasks.length}` : at ? '' : 'Готов, сдам',
    more: q.tasks.map(t => el('div', {className: 'line'}, el('span', {}, questSay(t), questAlone(t, s) ? el('small', {textContent: ' это сделай сам'}) : ''),
      el('b', {textContent: t.done ? 'Готово' : Math.floor(t.part * 100) + '%'}))),
  })
}

chores.quests = {
  draw() {
    const p = cfg.quests, s = state.quests || {quests: {}, wait: {}, hands: [], read: 0, count: 0}
    sheet('quests', [p, s], () => {
      const top = master({img: 'polar-bear', name: 'Делать квесты', note: 'Макрос сам берёт квест, идёт на нужное поле и сдаёт готовый.', on: p.on, put: on => putQuests({on})})
      if (!p.on) return [top]
      return [
        top,
        deck('Чьи квесты делать', s.count ? `Сдано: ${s.count}` : '', questGivers.map(g => questRow(g, s))),
        tuning('Как выполнять',
          choice('Сколько стоять на поле ради квеста', 'min', p.min, [2, 5, 10, 20].concat([2, 5, 10, 20].includes(p.min) ? [] : p.min).sort((a, b) => a - b).map(v => [v, v + ' мин']), min => putQuests({min})),
          choice('Сколько пчёл в улье', 'bees', [35, 25, 15, 10, 5].find(v => p.bees >= v) || 5, [[5, 'До 10'], [10, '10–14'], [15, '15–24'], [25, '25–34'], [35, '35 и больше']], bees => putQuests({bees}), false, 'На закрытые для тебя поля макрос не пойдёт.'),
          el('label', {className: 'line'}, el('span', {textContent: 'Ходить бить мобов, если просит квест'}), tickbox('mobs', p.mobs, mobs => putQuests({mobs})))),
      ]
    })
  },
}
