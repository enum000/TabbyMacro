// Вкладка «Сбор». Как собрать её из готовых частей, написано в chores.js. Список мест приходит от программы, см. collect.go.
let collectKinds = []

const putCollect = patch => save({collect: {...cfg.collect, ...patch}})

function collectThing(k, c, marks) {
  const m = marks[k.id] || {}, on = !!c.items[k.id], next = Date.parse(m.next)
  const far = k.gun && cfg.onFoot, lost = m.misses > 1, early = m.early > 2
  return thing({
    key: k.id, img: k.img, name: k.name, on, put: v => putCollect({items: {...c.items, [k.id]: v}}),
    note: !on ? k.note : far ? 'Пешком не дойти, нужна пушка' : m.enough ? 'Уже есть 10, больше игра не даёт' : m.shut ? 'Закрыто, сначала нужен квест' : lost ? `Не дошёл, попыток: ${m.misses}` : early ? 'Пока не даёт. Место открыто?' : k.note,
    at: !far && next > 0 ? next : 0, ready: 'Пора',
    more: k.id === 'antpass' && [choice('Когда взял пропуск', 'ants', c.ants, [[false, 'Оставить себе'], [true, 'Идти к муравьям']], ants => putCollect({ants}), false, 'Испытание длится до пяти минут. Старый амулет макрос оставит.')],
  })
}

const collectDecks = [
  ['beesmas', 'Beesmas', 'Пока идёт праздник'],
  ['daily', 'Раздатчики', 'Тикеты, мёд, ягоды и пропуска'],
  ['boost', 'Бустеры полей', 'По очереди, раз в 15 минут'],
  ['match', 'Memory Match', 'Макрос сам открывает карточки, вход стоит мёда'],
]

chores.collect = {
  draw() {
    const c = cfg.collect, marks = state.collect || {}
    sheet('collect', [c, marks, cfg.onFoot, collectKinds.length], () => {
      const top = master({img: 'ticket', name: 'Собирать по таймеру', note: 'Макрос сам сходит, когда место готово, и вернётся фармить.', on: c.on, put: on => putCollect({on})})
      if (!c.on) return [top]
      return [
        top,
        ...collectDecks.map(([id, title, note]) => deck(title, note, collectKinds.filter(k => k.group === id).map(k => collectThing(k, c, marks)))),
        tuning('Как собирать',
          collectKinds.some(k => k.group === 'boost' && c.items[k.id]) ? choice('Когда бустер усилил поле', 'boost', c.boost, [['mine', 'Идти, если оно моё'], ['any', 'Идти на любое'], ['stay', 'Не менять поле']], boost => putCollect({boost})) : '',
          el('div', {style: 'align-self:end'}, button('collectall', 'Обойти всё сейчас', () => post('collect').then(v => toast(v.error ? upper(v.error) : 'Обойду всё после поля', v.error)), !online))),
      ]
    })
  },
}
