// Первая настройка: спрашивает только то, что макрос не узнает сам и без чего не начать, и коротко учит, как его запускать.
// Идёт один раз, после входа и до меню. Ответы сохраняются сразу, поэтому выйти можно на любом шаге. Пройти снова можно из помощи.
const setup = {
  step: 0, on: false, looked: null, looking: false,

  // Кто уже настроил улей и поля в прежней версии, тому показывать нечего.
  // Начавшись, она идёт до конца: ответы по дороге её не закрывают.
  open() {
    if (cfg && !cfg.taught && !(cfg.hive && queue().length)) setup.on = true
    return !!cfg && !busy() && setup.on
  },

  start() { setup.step = 0; setup.on = true; setup.looked = null; draw(); arrive() },

  done() {
    cfg.taught = true
    setup.on = false
    tab = 'farm'
    save({taught: true})
    arrive()
  },

  // Пропустить можно с любого шага: то, что уже отвечено, остаётся.
  async skip() {
    cfg.taught = true
    setup.on = false
    tab = 'farm'
    draw(); arrive()
    const v = await post('config', {taught: true})
    v.error ? toast(upper(v.error), true) : toast('Вернуться к настройке можно в «Помощи»', false, 4500)
  },

  go(by) {
    const side = Math.sign(by)
    setup.step += by
    setup.looked = null
    draw()
    ;[...$('setupBody').children].forEach((e, i) => play(e, [{opacity: 0, transform: `translateX(${side * 36}px)`}, {opacity: 1, transform: 'none'}], 420, {delay: i * 45}))
  },

  async look() {
    setup.looking = true; draw()
    const v = await post('look')
    setup.looking = false; setup.looked = v
    if (!v.error && v.speed && setup.steps[setup.step][0] === 'speed') save({speed: v.speed})
    draw()
  },

  steps: [
    ['hive', () => !!cfg.hive, () => [
      el('h1', {textContent: 'Какой у тебя улей?'}),
      el('p', {textContent: 'Займи улей в игре и выбери его номер. Шестой у красной пушки, дальше пятый, четвёртый и так далее.'}),
      el('div', {className: 'ask hiveRow', role: 'group', ariaLabel: 'Номер улья'}, ...[1, 2, 3, 4, 5, 6].map(i => {
        const b = setup.pick('sHive' + i, cfg.hive === i, () => save({hive: i}), '', String(i))
        b.setAttribute('aria-label', `Улей ${i}`)
        return b
      }), el('span', {className: 'gun'}, pic('cannon'), 'Пушка')),
    ]],
    ['speed', () => true, () => {
      const n = el('input', {type: 'number', min: 10, max: 150, step: .1, value: cfg.speed, disabled: !online}), v = setup.looked
      n.dataset.key = 'sSpeed'
      n.setAttribute('aria-label', 'Скорость в игре')
      n.onchange = () => { const x = n.valueAsNumber; n.value = isNaN(x) ? cfg.speed : Math.min(150, Math.max(10, x)); save({speed: +n.value}) }
      const said = !v ? '' : v.error ? upper(v.error) : v.speed ? 'Прочитал из игры. Всё верно? Жми «Далее».' : 'Строку Movespeed не вижу. Открой её в игре и попробуй ещё раз или впиши число сам.'
      return [
        el('h1', {textContent: 'Какая у тебя скорость?'}),
        el('p', {textContent: 'В игре нажми на шестерёнку слева вверху и пролистай до строки Movespeed. Впиши это число или пусть макрос прочитает его сам.'}),
        el('div', {className: 'ask speedRow'}, n, setup.lookButton('Прочитать из игры')),
        el('p', {className: v && (v.error || !v.speed) ? 'said bad' : 'said', role: 'status', textContent: said || 'Смотри без Haste: ускорения макрос учитывает сам.'}),
      ]
    }],
    ['sprinkler', () => true, () => [
      el('h1', {textContent: 'Где у тебя спринклер?'}),
      el('p', {textContent: 'Номер слота внизу экрана в игре. Если спринклера ещё нет, выбери «Нет».'}),
      el('div', {className: 'ask slotRow', role: 'group', ariaLabel: 'В каком слоте спринклер'}, ...[[0, 'Нет'], ...range(1, 7)].map(([v, name]) => setup.pick('sSpr' + v, cfg.sprinkler === v, () => save({sprinkler: v}), v ? 'sprinkler' : '', name))),
      cfg.sprinkler > 0 && choice('Сколько спринклеров ставить', 'sCnt', cfg.sprCount, range(1, 4), v => save({sprCount: v})),
    ]],
    ['fields', () => queue().length > 0, () => {
      const q = queue()
      return [
        el('h1', {textContent: 'Где будем фармить?'}),
        el('p', {textContent: 'Выбери поля, которые у тебя открыты. Если их несколько, макрос ходит по ним по очереди.'}),
        el('div', {className: 'ask beds'}, ...kinds.map(([title, kind, names]) => el('section', {className: 'k-' + kind}, el('h3', {textContent: title}), ...names.filter(routeOf).map(name => {
          const has = q.includes(name), b = button('s' + name, '', () => save(queued(has ? q.filter(n => n !== name) : [...q, name])), !online, 'field')
          b.append(fieldPic(name), el('b', {textContent: name}), has ? ico('ok') : '')
          b.setAttribute('aria-pressed', has)
          if (has) b.dataset.has = ''
          return b
        })))),
      ]
    }],
    ['ready', () => true, () => {
      const v = setup.looked, tell = (key, icon, title, sub) => el('li', {}, el('kbd', {textContent: key}), el('div', {}, el('b', {textContent: title}), el('span', {textContent: sub})), ico(icon))
      const saw = (ok, yes, no) => el('p', {className: ok ? 'saw' : 'saw bad'}, ico(ok ? 'ok' : 'warn'), ok ? yes : no)
      return [
        el('h1', {textContent: 'Как запускать'}),
        el('p', {textContent: 'Открой Bee Swarm, встань у своего улья и нажми F1.'}),
        el('ol', {className: 'ask keys'}, tell('F1', 'play', 'Старт', 'Дальше не трогай мышь и клавиши.'), tell('F2', 'pause', 'Пауза', 'Ещё раз F2, и он продолжит.'), tell('F3', 'stop', 'Стоп', 'Останавливает сразу.')),
        el('div', {className: 'ask seen', role: 'status'}, setup.lookButton('Проверить, видит ли макрос игру'),
          ...[v && v.error && saw(false, '', upper(v.error)),
          v && !v.error && saw(true, `Вижу игру, окно ${v.w} на ${v.h}`),
          v && !v.error && saw(v.bagSeen, 'Вижу рюкзак', 'Не вижу рюкзак. Полоска Pollen вверху игры должна быть открыта.')].filter(Boolean)),
      ]
    }],
  ],

  // Картинка, если она есть, появляется только на выбранной плитке.
  pick(key, on, f, icon, name) {
    const b = button(key, '', f, !online, 'tile')
    b.append(on && icon ? pic(icon) : '', el('b', {textContent: name}))
    b.setAttribute('aria-pressed', on)
    return b
  },
  lookButton: name => button('sLook', setup.looking ? 'Смотрю на игру' : name, setup.look, setup.looking || !online, '', 'screen'),

  draw() {
    const [name, ok, make] = setup.steps[setup.step], last = setup.step === setup.steps.length - 1
    fill('setupDots', [setup.step], () => setup.steps.map((_, i) => el('i', {className: i === setup.step ? 'here' : i < setup.step ? 'past' : ''})))
    $('setup').dataset.step = name
    fill('setupSkip', [last], () => last ? [] : [button('sSkip', 'Пропустить', setup.skip)])
    fill('setupBody', [setup.step, setup.looked, setup.looking, online, cfg.hive, cfg.speed, cfg.sprinkler, cfg.sprCount, queue(), routes.length], make)
    fill('setupNav', [setup.step, ok(), online], () => [
      setup.step ? button('sBack', 'Назад', () => setup.go(-1)) : el('span'),
      last ? button('sNext', 'Открыть меню', setup.done, !online, 'main') : button('sNext', 'Далее', () => setup.go(1), !ok() || !online, 'main'),
    ])
  },
}
