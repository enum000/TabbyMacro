// Вкладка «Плантеры». Как собрать её из готовых частей, написано в chores.js.
const planterNames = {PlasticPlanter: 'Plastic', CandyPlanter: 'Candy', BlueClayPlanter: 'Blue Clay', RedClayPlanter: 'Red Clay', TackyPlanter: 'Tacky', PesticidePlanter: 'Pesticide',
  HeatTreatedPlanter: 'Heat-Treated', HydroponicPlanter: 'Hydroponic', PetalPlanter: 'Petal', PlanterOfPlenty: 'Planter Of Plenty', PaperPlanter: 'Paper', TicketPlanter: 'Ticket'}
const onceOnly = ['PaperPlanter', 'TicketPlanter']
const nectarOn = {Comforting: ['Dandelion', 'Bamboo', 'Pine Tree'], Motivating: ['Stump', 'Spider', 'Mushroom', 'Rose'], Satisfying: ['Pineapple', 'Sunflower', 'Pumpkin'],
  Refreshing: ['Coconut', 'Strawberry', 'Blue Flower'], Invigorating: ['Pepper', 'Mountain Top', 'Clover', 'Cactus']}

const putPlanters = patch => save({planters: {...cfg.planters, ...patch}})
const flip = (list, v, on) => on ? [...list, v] : list.filter(x => x !== v)
const tellPlanter = (slot, what, more) => post('planter', {slot, what, ...more}).then(v => toast(v.error ? upper(v.error) : {now: 'Соберу после поля', clear: 'Забыл', stands: 'Отметил, схожу к нему', seek: 'Поищу ещё раз'}[what], v.error))

// Что стоит на полях прямо сейчас.
function placedPlanters(slots) {
  return slots.map((s, i) => {
    if (!s.planter) return null
    const from = Date.parse(s.placed), to = Date.parse(s.ready)
    return thing({
      key: 'slot' + i, img: s.planter, name: planterNames[s.planter], note: `${s.field}, ${s.nectar}`, at: to, ready: s.found && to === from ? 'Схожу посмотреть' : 'Пора собирать', done: s.found && to === from ? undefined : to > from ? Math.max(0, (Date.now() - from) / (to - from)) : 1,
      more: [button('now' + i, 'Собрать сейчас', () => tellPlanter(i, 'now'), !online), button('clear' + i, 'Я собрал сам', () => tellPlanter(i, 'clear'), !online)],
    })
  }).filter(Boolean)
}

// Плантер, который человек поставил сам: макросу надо сказать, какой он и где.
let mine = {}
function strangerPlanter(s) {
  const out = s.slots.filter(x => x.planter)
  if (out.length > 2) return []
  const kinds = Object.entries(planterNames).filter(([id]) => !out.some(x => x.planter === id)), fields = Object.values(nectarOn).flat().filter(f => !out.some(x => x.field === f))
  const planter = kinds.some(([id]) => id === mine.planter) ? mine.planter : (kinds.find(([id]) => s.absent.includes(id)) || kinds[0])[0]
  const field = fields.includes(mine.field) ? mine.field : fields.includes(s.stray) ? s.stray : fields[0]
  return [thing({
    key: 'mine', img: ico('plus'), name: 'Уже стоит свой плантер?',
    note: s.stray ? (s.stray === '?' ? 'Игра говорит, что стоят три. ' : `На ${s.stray} уже стоит плантер. `) + 'Отметь, какой и где' : 'Отметь его, и макрос соберёт, когда вырастет',
    more: [el('div', {className: 'row', style: 'align-items:end'},
      pick('Плантер', 'mine kind', planter, kinds, v => { mine = {planter: v, field}; draw() }),
      pick('Поле', 'mine field', field, fields.map(f => [f, f]), v => { mine = {planter, field: v}; draw() }),
      button('mine put', 'Отметить', () => { mine = {}; opened = ''; tellPlanter(0, 'stands', {planter, field}) }, !online))],
  })]
}

// Какие нектары держать, до скольких процентов и на каких полях.
function nectarThings(p, have) {
  return p.goals.map((g, i) => {
    const put = patch => putPlanters({goals: p.goals.map((x, n) => n === i ? {...x, ...patch} : x)}), has = have[g.name]
    const on = nectarOn[g.name].filter(f => p.fields.includes(f))
    return thing({
      key: 'nectar ' + g.name, img: 'nectar-' + g.name.toLowerCase(), name: g.name, on: g.min > 0, put: v => put({min: v ? 80 : 0}),
      note: on.length ? on.join(', ') : 'Не выбрано ни одного поля', right: g.min > 0 && has >= 0 ? `${Math.round(has)}%` : '',
      more: [
        choice('Держать не меньше', 'min', g.min, [20, 40, 60, 80, 100].concat([20, 40, 60, 80, 100].includes(g.min) ? [] : g.min).sort((a, b) => a - b).map(v => [v, v + '%']), v => put({min: v})),
        choice('Где ставить', 'at', null, nectarOn[g.name].map(f => [f, f]), f => putPlanters({fields: flip(p.fields, f, !p.fields.includes(f))})),
      ].map((c, n) => { // полей можно выбрать несколько
        if (n) for (const b of c.querySelectorAll('button')) b.setAttribute('aria-pressed', p.fields.includes(b.textContent))
        return c
      }),
    })
  })
}

// Свои плантеры: у каждого из трёх мест свой список, по кругу.
function ownThings(p) {
  const all = Object.values(nectarOn).flat()
  return p.own.map((steps, i) => {
    const put = list => putPlanters({own: p.own.map((x, n) => n === i ? list : x)}), first = steps[0]
    const used = p.own.flat().map(s => s.planter), spare = Object.keys(planterNames).find(k => !used.includes(k)) || 'PlasticPlanter'
    const free = all.find(f => !p.own.flat().some(s => s.field === f)) || 'Pine Tree'
    return thing({
      key: 'own' + i, img: first ? first.planter : ico('planters'), name: first ? steps.map(s => planterNames[s.planter]).join(', ') : `Место ${i + 1} свободно`,
      note: first ? steps.map(s => s.field).join(', ') : 'Нажми на карандаш и выбери плантер',
      more: [
        ...steps.map((s, n) => el('div', {className: 'row', style: 'align-items:end'},
          pick(n ? 'Потом' : 'Плантер', `p${i} ${n}`, s.planter, Object.entries(planterNames), v => put(steps.map((x, m) => m === n ? {...x, planter: v} : x))),
          pick('Поле', `f${i} ${n}`, s.field, all.map(f => [f, f]), v => put(steps.map((x, m) => m === n ? {...x, field: v} : x))),
          button(`drop${i} ${n}`, 'Убрать', () => put(steps.filter((_, m) => m !== n)), !online))),
        steps.length < 9 && button('step' + i, first ? 'Добавить следующий' : 'Выбрать плантер', () => put([...steps, {planter: spare, field: free}]), !online, 'add', 'plus'),
      ],
    })
  })
}

chores.planters = {
  draw() {
    const p = cfg.planters, s = state.planters || {slots: [], have: {}, absent: []}
    sheet('planters', [p, s.slots, s.absent, s.stray, mine, Object.entries(s.have).map(([k, v]) => [k, Math.round(v)]), Math.floor(Date.now() / 3e5)], () => {
      const top = master({img: 'PlasticPlanter', name: 'Ставить плантеры', note: 'Макрос сам поставит, дождётся, соберёт и подберёт добычу.', on: p.on, put: on => putPlanters({on})})
      if (!p.on) return [top]
      const placed = placedPlanters(s.slots), auto = p.mode === 'auto'
      return [
        top,
        deck('Сейчас на полях', '', [...placed, ...strangerPlanter(s)]),
        choice('Что ставить', 'mode', p.mode, [['auto', 'Выбирает макрос'], ['own', 'Выбираю я']], mode => putPlanters({mode}), false,
          auto ? 'Смотрит, какого нектара мало, и ставит лучший плантер на подходящее поле.' : 'Три места. Если на месте несколько плантеров, они идут по кругу.'),
        auto ? deck('Нектары', '', nectarThings(p, s.have)) : deck('Мои плантеры', '', ownThings(p)),
        auto && deck('Какие плантеры брать', s.absent.length ? 'Те, которых нет в инвентаре, макрос пропустит' : '', Object.entries(planterNames).map(([id, name]) => thing({
          key: id, img: id, name, on: p.kinds.includes(id), put: v => putPlanters({kinds: flip(p.kinds, id, v)}),
          note: p.kinds.includes(id) && s.absent.includes(id) ? 'Не нашёл в инвентаре' : onceOnly.includes(id) ? 'Одноразовый' : '',
        }))),
        tuning('Как собирать',
          choice('Когда', 'hours', p.hours, [[0, auto ? 'Сам решит' : 'Когда вырастет'], ...auto ? [[-1, 'Когда вырастет']] : [], [1, 'Через час'], [2, '2 ч'], [4, '4 ч']], hours => putPlanters({hours})),
          choice('Сколько держать сразу', 'most', p.most, [[1, '1'], [2, '2'], [3, '3']], most => putPlanters({most})),
          el('label', {className: 'line'}, el('span', {textContent: 'Подбирать добычу вокруг плантера'}), tickbox('loot', p.loot, loot => putPlanters({loot}))),
          s.absent.length ? button('seek', 'Искать пропавшие ещё раз', () => tellPlanter(0, 'seek'), !online) : ''),
      ]
    })
  },
}
