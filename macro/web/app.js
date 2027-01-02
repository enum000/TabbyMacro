const $ = id => document.getElementById(id)
const idle = {mode: 'idle', text: '', error: '', bag: -1, field: '', phase: '', last: '', log: [], rev: 0, cycles: 0, runSec: 0, farmSec: 0, hiveSec: 0, recSec: 0, graph: []}
let version = ''
let cfg = null, routes = [], roads = {}, backs = {}, state = idle
let online = true
let refusal = ''   // программа отказалась выполнить нажатие
let hushed = ''    // сообщение, на которое нажали «Понятно» или «Потом»
let tab = sessionStorage.getItem('tab') || 'farm' // открытая вкладка: после смены языка остаётся та же
sessionStorage.removeItem('tab')
let natro = {fields: {}, patterns: [], locs: []} // что умеет Natro
let open = ''      // поле, у которого открыты настройки
let adding = false // открыт список полей
let sure = false   // удаление просят подтвердить

const busy = () => state.mode !== 'idle'
const two = n => String(n).padStart(2, '0')
const clock = s => s >= 3600 ? `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}` : `${Math.floor(s / 60)}:${two(s % 60)}`
const upper = s => s.charAt(0).toUpperCase() + s.slice(1)

function el(tag, props, ...kids) {
  const e = Object.assign(document.createElement(tag), props)
  e.append(...kids)
  return e
}

// ico — значок из index.html (Fluent UI System Icons, лицензия в icons-license.txt), pic — картинка из игры.
const svg = 'http://www.w3.org/2000/svg'
const shots = ['hive', 'cannon'] // места в игре: снимок понятнее значка
function ico(name) {
  if (shots.includes(name)) return pic(name)
  const s = document.createElementNS(svg, 'svg'), u = document.createElementNS(svg, 'use')
  s.setAttribute('class', 'i'); s.setAttribute('aria-hidden', 'true'); u.setAttribute('href', '#i-' + name)
  s.append(u)
  return s
}
const pic = name => el('img', {src: `img/${name}.png`, alt: ''})
const fieldPic = name => kinds.some(k => k[2].includes(name)) ? pic(name.toLowerCase().replaceAll(' ', '-')) : ico('flower')

// --- связь с программой ---

async function post(path, body) {
  try {
    const r = await fetch('/api/' + path, {method: 'POST', body: JSON.stringify(body || {})})
    return await r.json()
  } catch {
    online = false
    draw()
    return {error: 'нет связи с программой'}
  }
}

async function act(path, body) {
  await saving
  const v = await post(path, body)
  refusal = v.error || ''
  if (refusal) hushed = ''
  draw()
  return v
}

function take(all) {
  cfg = all.config; routes = all.routes || []; roads = all.roads || {}; backs = all.backs || {}; natro = all.natro; kindsOfTokens = all.tokenKinds || []; collectKinds = all.collectKinds || []
  if (version && version !== all.version) location.reload() // программу обновили, а страница прежняя
  version = all.version
  $('ver').textContent = 'Версия ' + version
}

async function load() {
  try {
    await saving
    const all = await (await fetch('/api/all')).json()
    if (!all.config) return false // ещё не вошли
    const waited = cfg && pending()
    take(all)
    if (waited && routeOf(waited) && cfg.many && !cfg.routes.includes(routeOf(waited).id)) save(queued([...queue(), waited])) // путь появился: поле встаёт в очередь
    fillForm(); draw()
    return true
  } catch { online = false; draw(); return false }
}

// Отправляем только то, что поменялось: остальное программа оставит как есть.
let saving = Promise.resolve(), waiting = 0, savedTimer
function save(patch) {
  Object.assign(cfg, patch)
  waiting++
  saving = saving.then(async () => {
    const v = await post('config', patch)
    waiting--
    if (v.config && !waiting) { cfg = v.config; draw() }
    if (v.error || $('setup').hidden) toast(v.error ? upper(v.error) : 'Сохранено', v.error) // в первой настройке выбор и так виден
  })
  draw()
}
function toast(t, bad, ms = bad ? 6000 : 1800) {
  $('saved').textContent = t
  $('saved').className = bad ? 'bad' : ''
  play($('saved'), [{opacity: 0, translate: '0 18px', scale: '.94'}, {opacity: 1, translate: 'none', scale: '1'}], 320)
  clearTimeout(savedTimer)
  savedTimer = setTimeout(() => { $('saved').textContent = '' }, ms)
}

// --- что происходит сейчас ---

const again = 'и попробуй ещё раз'
const troubles = [
  [/не нашёл окно Roblox/, 'Не вижу игру', `Открой Bee Swarm ${again}.`],
  [/свёрнуто или слишком маленькое/, 'Окно игры слишком маленькое', `Разверни окно Roblox ${again}.`],
  [/не вышло вперёд|всё время теряется/, 'Игра не впереди', `Кликни по окну Roblox ${again}. Не открывай поверх него другие окна.`],
  [/отключила от сервера/, 'Игра отключилась', 'Вернуться не получилось. Зайди в Bee Swarm, займи улей и нажми «Старт».'],
  [/окно Roblox закрылось/, 'Игра закрылась', 'Открой Bee Swarm, займи улей и нажми «Старт».'],
  [/подсказку у улья/, 'Не вижу твой улей', `Займи улей в игре ${again}. Если улей уже твой, поставь больше секунд в настройке «Ждать появления у улья».`],
  [/не вижу полоску Pollen/, 'Не вижу рюкзак', 'Полоска Pollen вверху игры должна быть открыта. Нажми «Проверить экран» и посмотри, что видит макрос.', 'check'],
  [/Pollen пропала/, 'Рюкзак пропал с экрана', 'Похоже, игра вылетела или открыто меню. Вернись в игру и нажми «Старт».'],
  [/в улье не сдаётся/, 'Улей не принимает пыльцу', `Проверь, что после ресета персонаж появляется у своего улья, ${again}.`],
  [/пыльца на поле «(.*)» не прибавляется/, 'Пыльца не прибавляется', 'Похоже, персонаж не доходит до поля «$1». Проверь путь: нажми «Проверить» и посмотри, куда он придёт.', 'field'],
  [/запись прервана/, 'Запись прервалась', 'Впереди оказалось другое окно. Запиши путь ещё раз и не выходи из игры, пока не нажмёшь F2.'],
  [/выбери номер/, 'Какой у тебя улей?', 'Выбери номер улья в настройках. Шестой стоит у красной пушки, дальше пятый, четвёртый и так далее.'],
  [/дорогу от улья (\d)/, 'Нет дороги до угла', 'Для улья $1 ещё нет общих дорог. Они появятся сами, как только будут готовы на сервере.'],
  [/E не нажимай/, 'E тут не нужна', 'Просто дойди до места и жми F2. Запиши дорогу ещё раз.'],
  [/здесь камеру не поворачивай/, 'Камеру поворачивать нельзя', 'На этом куске иди боком, без Б и Ю. Запиши дорогу ещё раз.'],
  [/не дошёл до улья/, 'Не дошёл до улья', 'Дорога домой сбилась. Снимок сохранён в папке макроса. Нажми «Проверить дорогу» ещё раз или выбери другое поле.'],
  [/камеру повернули/, 'Такой поворот камеры не повторить', 'Поворачивай камеру только клавишами Б и Ю, без мышки и стрелок. Запиши путь ещё раз.'],
  [/никуда не пош/, 'Путь пустой', 'Запиши ещё раз: сначала дойди до середины поля, потом нажми F2.'],
  [/длиннее пяти минут/, 'Запись слишком длинная', 'Путь должен занять меньше пяти минут. Запиши его ещё раз.'],
  [/жмёт ходьбу/, 'Не получилось сделать ресет', `Отпусти клавиши ходьбы ${again}.`],
  [/сначала запиши путь до поля (.+)/, 'Туда ещё нет пути', 'Запиши путь до поля $1 или выбери другое поле.'],
  [/сначала выбери пол/, 'Где фармить?', 'Добавь поле на вкладке «Поля».'],
  [/сначала запиши/, 'Фармить пока негде', 'Добавь поле на вкладке «Поля».'],
]

const routeOf = name => routes.find(r => r.name === name)
const plan = () => cfg.many ? cfg.routes.map(id => routes.find(r => r.id === id)).filter(Boolean) : [routeOf(cfg.field)].filter(Boolean)
const farm = name => act('farm', {name})
const start = () => act('start'), stop = () => act('stop'), finish = () => act('finish'), pause = () => act('pause')
const record = name => { sure = false; return act('record', {name}) }
const recordRoad = hive => { sure = false; return act('road', {hive}) }
const recordBack = name => { sure = false; return act('back', {name}) }
const stageName = (n, field) => ['', `От улья ${cfg.hive} до пушки`, `От пушки до поля ${field}`, `По ${field} в угол поля`, `Из угла ${field} к пушке`, `От пушки к улью ${cfg.hive}`][n]
const stage = (n, name, redo) => { sure = false; return act('stage', {stage: n, name, redo}) }
const tryRoute = id => { sure = false; return act('try', {id}) }
const hush = key => () => { hushed = key; refusal = ''; draw(); post('dismiss') }

// guide — что делать на каждом этапе записи. Те же слова на острове, см. look.go.
const guide = (n, field) => ({
  1: ['Упрись в угол у пушки', 'Сразу в обе стенки. Камеру не крути'],
  3: [`Упрись в угол поля ${field}`, 'Сразу в две стенки. Камеру не крути'],
  4: ['Вернись в угол у пушки', 'Упрись в обе стенки. Камера только на Б и Ю'],
  5: ['Встань на свой улей', 'Камеру не крути, E не нажимай'],
}[n] || [`Встань в центр поля ${field}`, 'Камера только на Б и Ю, мышкой нельзя'])

function trouble(text) {
  for (const [re, title, sub, help] of troubles) {
    const m = text.match(re)
    if (m) return {title, sub: sub.split('$1').join(m[1] || ''), help, field: m[1]}
  }
  return {title: 'Остановился', sub: upper(text)}
}

// view решает, что показать наверху. Слова те же, что на острове поверх игры.
function view(s) {
  if (!online) return {tone: 'broken', title: 'Программа закрыта', sub: 'Запусти Tabby Macro снова.', acts: []}
  if (busy() && s.phase === 'wait') return {tone: 'wait', title: 'Кликни по игре', sub: 'Иначе макрос не может нажимать клавиши.', acts: []}
  if (s.mode === 'record' && s.phase === 'you') {
    const [title, hint] = s.oneWall ? ['Здесь только одна стенка', 'Иди вдоль неё до угла. Угла нет? Жми F2 ещё раз'] : guide(s.step || (s.hive ? 1 : 2), s.field)
    return {tone: 'you', title, sub: `${hint}. ${clock(s.recSec)}. Задел стенку? Жми F1${s.walls ? `, отмечено ${s.walls}` : ''}`, acts: [{text: 'Готово', key: 'F2', kind: 'main', f: finish}]}
  }
  if (busy()) return {quiet: true, now: s.halting ? 'Останавливаюсь' : s.phase === 'pause' ? 'Пауза' : s.paused ? 'Сейчас встану на паузу' : s.mode === 'run' ? s.honey ? selling(s) : s.text : s.mode === 'try' ? 'Проверяю путь, не трогай мышь' : 'Не трогай мышь и клавиши'}

  const on = plan()
  const Start = {text: 'Старт', kind: 'main', f: start}
  const bad = refusal || s.error, badKey = 'error ' + bad
  if (bad && hushed !== badKey) {
    const t = trouble(bad), acts = [{text: 'Понятно', f: hush(badKey)}]
    const r = t.help === 'field' && routes.find(r => r.name === t.field)
    if (t.help === 'check') acts.push({text: 'Проверить экран', kind: 'main', f: look})
    else if (r) acts.push({text: 'Проверить', kind: 'main', f: () => tryRoute(r.id)})
    else if (on.length) acts.push(Start)
    return {tone: 'broken', title: t.title, sub: t.sub, acts}
  }
  const lastKey = s.last + s.lastID
  const at = s.lastAt && hushed !== lastKey + s.lastAt && s.lastAt
  if (s.last === 'stopped' && at) return {tone: 'calm', title: 'Остановлен', sub: stageName(at, s.lastName),
    acts: [Start]}
  if (s.last && s.lastBack && at) {
    const redo = text => ({text, name: 'redo' + at, f: () => stage(at, s.lastName, true)}), ok = text => ({text, f: hush(lastKey + at)})
    return s.last === 'recorded' ? {tone: 'calm', title: 'Этап записан', sub: stageName(at, s.lastName),
      acts: [ok('Потом'), redo('Записать заново'), {text: 'Проверить', name: 'try' + at, kind: 'main', f: () => stage(at, s.lastName)}]}
      : {tone: 'calm', title: 'Персонаж там, где надо?', sub: stageName(at, s.lastName), acts: [{...ok('Да'), kind: 'main'}]}
  }
  if (s.last && s.lastBack && !s.lastAt && hushed !== lastKey) {
    const later = {text: 'Потом', f: hush(lastKey)}, name = s.lastHive ? '' : s.lastName, redo = text => ({text, name: 'back' + name, f: () => s.whole ? act('again') : recordBack(name)})
    return s.last === 'recorded' ? {tone: 'calm', title: s.whole ? `${s.lastName}: записано всё` : 'Дорога домой записана', sub: 'Проверь: макрос сам сходит на поле и вернётся к улью.',
      acts: [later, redo('Записать заново'), {text: 'Проверить', name: s.lastID, kind: 'main', f: () => tryRoute(s.lastID)}]}
      : {tone: 'calm', title: 'Дошёл домой', sub: 'Персонаж должен стоять у твоего улья.',
        acts: [later, {text: 'Да, фармить', kind: 'main', f: start}]}
  }
  if (s.lastHive && hushed !== lastKey && roads[s.lastHive]?.id === s.lastID) {
    const n = s.lastHive, later = {text: 'Потом', f: hush(lastKey)}, redo = text => ({text, name: 'road' + n, f: () => recordRoad(n)})
    if (s.last === 'recorded') return {tone: 'calm', title: `Дорога от улья ${n} записана`, sub: 'Проверь, дойдёт ли макрос до угла.',
      acts: [later, redo('Записать заново'), {text: 'Проверить', name: s.lastID, kind: 'main', f: () => tryRoute(s.lastID)}]}
    if (s.last === 'tried') return {tone: 'calm', title: 'Персонаж в углу?', sub: on.length ? 'Если да, можно фармить: поля уже записаны и подходят для этого улья.' : 'Он должен упереться в обе стенки.',
      acts: [on.length ? {text: 'Да, фармить', kind: 'main', f: start} : {text: 'Да', kind: 'main', f: hush(lastKey)}]}
  }
  const made = s.last && hushed !== lastKey && routes.find(r => r.id === s.lastID)
  if (made) {
    const later = {text: 'Потом', f: hush(lastKey)}
    if (s.last === 'recorded') return {tone: 'calm', title: `Путь до ${s.lastName} записан`, sub: 'Проверь, туда ли он приводит.',
      acts: [later, {text: 'Записать заново', name: made.name, f: () => record(made.name)}, {text: 'Проверить', name: made.id, kind: 'main', f: () => tryRoute(made.id)}]}
    if (s.last === 'tried') return {tone: 'calm', title: `Дошёл. Это ${s.lastName}?`, sub: 'Персонаж должен стоять посреди поля.',
      acts: [later, {text: 'Да, фармить', name: made.id, kind: 'main', f: () => farm(made.name)}]}
  }
  return {quiet: true, now: !cfg.hive ? 'Выбери номер улья' : !queue().length ? pending() ? `Нужен путь до поля ${pending()}` : 'Добавь поле' : !roads[cfg.hive] ? `Нет дорог от улья ${cfg.hive}` : 'Готов'}
}

// selling — чем сейчас заняты пчёлы у улья.
const big = n => { for (const [v, name] of [[1e12, ' трлн'], [1e9, ' млрд'], [1e6, ' млн'], [1e3, ' тыс']]) if (n >= v) return (n / v).toFixed(1).replace('.0', '').replace('.', ',') + name; return String(n) }
const selling = s => !s.full ? 'Сдаю мёд, ' + clock(s.honey) : s.balloonEta ? 'Сдаю шар, ещё ' + clock(s.balloonEta) : 'Сдаю шар, ' + clock(s.honey)

// raw — что просили написать: на странице может стоять уже перевод
const text = (e, t) => { if (e.raw !== t) { e.raw = t; e.textContent = t } }
let actsAre = '', actsAt = 0, lampIs = ''
const lamps = {hands: 'hand', you: 'pin', wait: 'click', broken: 'warn'}

function drawStatus() {
  const s = state, v = view(s)
  const came = $('say').hidden && !v.quiet
  $('say').hidden = !!v.quiet
  if (came) rise($('say'), 40)
  if (!v.quiet) {
    if (!came && $('title').raw !== v.title) rise($('title').parentNode, 8)
    $('say').dataset.tone = v.tone
    text($('title'), v.title); text($('sub'), v.sub)
    const field = s.lastName || cfg.field, lamp = lamps[v.tone] || 'field ' + field
    if (lamp !== lampIs) { lampIs = lamp; $('lamp').replaceChildren(lamps[v.tone] ? ico(lamp) : field ? fieldPic(field) : pic('app')) }
  }
  const is = JSON.stringify(v.acts || [])
  if (is !== actsAre) {
    const focused = $('acts').contains(document.activeElement)
    actsAre = is; actsAt = Date.now()
    $('acts').replaceChildren(...(v.acts || []).map((a, i) => {
      const b = el('button', {type: 'button', className: a.kind || ''}, a.text)
      if (a.key) b.append(' ', el('kbd', {textContent: a.key}))
      // двойной клик не должен попасть в кнопку, которая появилась на том же месте
      b.onclick = () => { if (Date.now() - actsAt > 350) view(state).acts?.[i]?.f() }
      return b
    }))
    if (focused) $('acts').querySelector('button:last-child')?.focus()
  }

  text($('now'), v.now || (busy() ? {record: 'Запись пути', try: 'Проверка пути'}[s.mode] || s.text : 'Стоит'))
  text($('hiveNo'), cfg.hive ? String(cfg.hive) : 'не выбран')
  fill('go', [s.mode, s.paused, online, plan().length, !!roads[cfg.hive]], () => {
    const b = (key, label, f, off, kind, icon, k) => { const e = button(key, label, f, off, kind, icon); e.append(' ', el('kbd', {textContent: k})); return e }
    if (s.mode === 'run') return [s.paused ? b('pause', 'Дальше', pause, !online, '', 'play', 'F2') : b('pause', 'Пауза', pause, !online, '', 'pause', 'F2'), b('stop', 'Стоп', stop, !online, 'main', 'stop', 'F3')]
    if (busy()) return [b('stop', s.mode === 'record' ? 'Отменить запись' : 'Стоп', stop, !online, 'main', 'stop', 'F3')]
    return [b('start', 'Старт', start, !online || !plan().length || !roads[cfg.hive], 'main', 'play', 'F1')]
  })

  const seen = s.bag >= 0
  text($('bagText'), seen ? Math.round(s.bag * 100) + '%' : 'не видно')
  $('bagFill').style.transform = `scaleX(${seen ? Math.min(1, s.bag) : 0})`
  $('bagMark').style.left = cfg.bagFull + '%'
  $('bagMark').hidden = !seen
}

function drawLog() {
  const s = state, stats = []
  if (s.mode === 'run') stats.push(['Работает', clock(s.runSec)])
  if (s.mode === 'run' && s.balloonIn >= 0 && !s.full) stats.push(['Шар через', clock(s.balloonIn)])
  if (s.saved > 0) stats.push(['Вернулся сам', s.saved])
  if (s.farmSec + s.hiveSec + s.cycles > 0) stats.push(['Кругов', s.cycles], ['На поле', clock(s.farmSec)], ['В улье', clock(s.hiveSec)])
  const got = Object.values(s.tokens || {}).reduce((a, b) => a + b, 0)
  if (got) stats.push(['Токенов', got])
  $('stats').hidden = !stats.length
  $('stats').replaceChildren(...stats.map(([n, x]) => el('span', {}, n, el('b', {textContent: x}))))
  fill('lines', s.log, () => s.log.length ? [...s.log].reverse().map(l => {
    const [, at, what] = l.match(/^(\S+)\s+(.*)$/) || ['', '', l]
    const row = el('div', {}, el('time', {textContent: at}), what)
    row.dataset.mv = l
    return row
  }) : [el('p', {className: 'note', textContent: 'Здесь появится всё, что делает макрос.'})])
}

// --- вкладки ---

const tabs = [['farm', 'Поля'], ['planters', 'Плантеры'], ['collect', 'Сбор'], ['quests', 'Квесты'], ['tokens', 'Токены'], ['settings', 'Настройки']]
  .filter(([id]) => !['planters', 'collect', 'quests'].includes(id) || chores[id])
const aside = [['log', 'Журнал'], ['help', 'Помощь']] // справа, только значки
function show(name) {
  const order = [...tabs, ...aside].map(t => t[0]), side = Math.sign(order.indexOf(name) - order.indexOf(tab))
  tab = name; sure = false
  atOnce(draw, () => { $('page').scrollTop = 0; if (side) enter($(name), side) })
}
$('tabs').append(...[...tabs, ...aside].map(([id, label]) => {
  const small = aside.some(a => a[0] === id)
  const b = el('button', {type: 'button', onclick: () => show(id)}, ico(id), small ? '' : label)
  if (small) { b.title = label; b.setAttribute('aria-label', label) }
  b.dataset.tab = id
  return b
}), el('div', {id: 'who'}))
$('hive').onclick = () => show('settings')
const owner = () => !!beta.me?.owner // то, что нужно только создателю: супер-чек и снимки для обучения
$('toCheck').onclick = () => show('check')
$('teach').onclick = () => setup.start()

// Кто вошёл. Нажатие открывает «Выйти».
let leaving = false
function drawWho() {
  const me = beta.me
  fill('who', [me, leaving], () => {
    if (!me) return []
    const face = el('img', {src: me.avatar || 'img/app.png', alt: ''})
    face.onerror = () => { face.onerror = null; face.src = 'img/app.png' }
    const b = el('button', {type: 'button', onclick: () => { leaving = !leaving; drawWho() }}, me.name, face)
    b.dataset.key = 'who'
    b.setAttribute('aria-expanded', leaving)
    return [b, leaving && el('div', {className: 'pop'}, el('b', {textContent: me.name}), el('span', {textContent: me.roles.join(', ')}), button('out', 'Выйти', () => { leaving = false; beta.signOut().then(e => e && toast(upper(e), true)) }))]
  })
}
addEventListener('pointerdown', e => { if (leaving && !$('who').contains(e.target)) { leaving = false; drawWho() } })

// --- вход ---

const gates = {
  check: ['Проверяю вход', 'Это займёт пару секунд.'],
  need: ['Tabby Macro', 'Макрос открыт для участников нашего сервера в Discord. Войди, и можно начинать.'],
  wait: ['Подтверди вход в браузере', 'Я открыл Discord в браузере. Нажми там «Авторизовать» и вернись сюда.'],
  'no-server': ['Тебя нет на сервере', 'Макрос открыт для участников нашего сервера в Discord. Зайди на сервер и попробуй ещё раз.'],
  'no-role': ['Нет доступа', 'Для твоего аккаунта Discord макрос пока закрыт.'],
  offline: ['Нет связи с сервером', 'Проверь интернет или включи VPN и попробуй ещё раз.'],
  old: ['Вышла новая версия', 'Эта больше не работает, нужно обновиться.'],
}

// --- новая версия ---

const unfresh = new Set() // на эти сообщения об обновлении уже ответили
// news — что нового в этой версии, коротко. Меняется с каждым выпуском.
const news = ['0.23.15', 'F2 ставит на паузу сразу, а не только на поле', 'F3 останавливает сразу, даже когда макрос читает экран']
const freshPage = () => button('freshpage', 'Что нового', () => post('update/page').then(v => v.error && toast(upper(v.error), true)))
const freshGo = () => button('freshgo', 'Обновить', () => post('update').then(v => v.error && toast(upper(v.error), true)), false, 'main')
// freshNow — что сказать об обновлении: ключ, слова, плохо ли это и кнопки.
function freshNow() {
  const u = state.update
  if (!u?.on) return null
  if (u.status === 'swap') return ['swap', 'Ставлю новую версию, макрос откроется сам.', false, []]
  if (u.from && version && !unfresh.has('from' + u.from)) return ['from' + u.from, 'Обновление установлено', false, [freshPage], [`Было ${u.from}, стало ${version}`, ...news[0] === version ? news.slice(1) : []]]
  if (u.error) return ['error' + u.version + u.error, `Обновиться не вышло: ${u.error}`, true, [freshPage, freshGo]]
  if (u.status === 'load') return ['load', `Качаю версию ${u.version}: ${u.done}%`, false, [freshPage]]
  if (u.status === 'ready' && cfg?.update) return ['ready' + u.version, `Версия ${u.version} готова. Она встанет сама при следующем запуске.`, false, [freshPage, freshGo]]
  if (u.status) return ['have' + u.version, `Вышла версия ${u.version}.`, false, [freshPage, freshGo]]
  if (u.bad) return ['bad' + u.bad, `Версию ${u.bad} поставить не вышло, вернул прежнюю. Она работает как раньше.`, true, [freshPage]]
  return null
}
function drawFresh() {
  const v = freshNow(), off = !online || !v || busy() || unfresh.has(v[0]) || beta.login !== 'ok' || $('foot').hidden
  $('fresh').hidden = off
  const u = state.update
  $('updNow').hidden = !u?.on
  if (u?.on) text($('updNow'), u.status === 'load' ? `Качаю версию ${u.version}: ${u.done}%` : u.status === 'swap' ? 'Ставлю новую версию, макрос откроется сам.'
    : u.error ? `Обновиться не вышло: ${u.error}` : u.status === 'ready' ? `Версия ${u.version} готова. Она встанет сама при следующем запуске.` : u.status ? `Вышла версия ${u.version}.`
      : u.newest ? `Стоит последняя версия, ${version}.` : `Стоит версия ${version}. Проверяю, нет ли новой.`)
  if (off) return
  $('fresh').classList.toggle('done', !!v[4])
  const say = () => v[4] ? el('div', {role: 'status'}, el('h2', {textContent: v[1]}), el('p', {textContent: v[4][0]}), v[4].length > 1 ? el('ul', {}, ...v[4].slice(1).map(s => el('li', {textContent: s}))) : '')
    : el('p', {textContent: v[1], className: v[2] ? 'bad' : '', role: 'status'})
  fill('fresh', [...v.slice(0, 3), v[4]], () => [say(), ...v[3].map(f => f()),
    v[0] !== 'swap' && button('freshlater', v[4] || !state.update.status ? 'Понятно' : 'Потом', () => { unfresh.add(v[0]); drawFresh() }, false, 'quiet')])
}

let alone = false // меню открыли, хотя игра закрыта
$('noGameGo').onclick = () => { alone = true; draw(); arrive() }
function drawGate() {
  const at = beta.login, closed = online && at !== 'ok'
  $('gate').hidden = !closed
  if (state.game && state.game !== 'none') alone = false
  const teach = online && !closed && setup.open()
  $('setup').hidden = !teach
  const none = online && !closed && !teach && state.game === 'none' && !alone
  $('nogame').hidden = !none
  for (const id of ['tabs', 'page', 'foot']) $(id).hidden = closed || none || teach
  if (none || teach) $('say').hidden = true
  if (teach) setup.draw()
  if (!closed) return
  $('say').hidden = true
  const [title, sub] = gates[at] || gates.offline
  text($('gateTitle'), title)
  text($('gateText'), at !== 'check' && at !== 'wait' && at !== 'need' && beta.text ? upper(beta.text) : sub)
  $('gateNote').hidden = at !== 'need'
  const up = at === 'old' && state.update?.on ? state.update : null
  if (up && (up.status === 'load' || up.status === 'swap')) text($('gateText'), up.status === 'swap' ? 'Ставлю новую версию, макрос откроется сам.' : `Качаю версию ${up.version}: ${up.done}%`)
  else if (up?.error) text($('gateText'), `Обновиться не вышло: ${up.error}`)
  fill('gateActs', [at, up?.status], () => {
    if (up) return up.status === 'load' || up.status === 'swap' ? [] : [freshGo(), freshPage()]
    const go = (key, label, f, kind) => button(key, label, () => f().then(e => e && toast(upper(e), true)), false, kind)
    if (at === 'check') return []
    if (at === 'wait') return [go('in', 'Открыть браузер ещё раз', beta.signIn), go('no', 'Отмена', beta.cancel)]
    if (at === 'need') return [go('in', 'Войти через Discord', beta.signIn, 'main')]
    if (at === 'no-server') return [go('join', 'Зайти на сервер', beta.join, 'main'), go('again', 'Проверить ещё раз', beta.again), go('in', 'Другой аккаунт', beta.signIn)]
    return [go('again', 'Проверить ещё раз', beta.again, 'main'), at === 'no-role' ? go('in', 'Другой аккаунт', beta.signIn) : '']
  })
}
// arrive — выезжает то, что открылось: меню или экран входа. Под приветствием не выезжает ничего, оно позовёт само, когда уйдёт.
function arrive() {
  if (document.documentElement.classList.contains('greeting')) return
  const one = [$('gate'), $('setup'), $('nogame')].find(e => !e.hidden)
  if (one) return void rise(one, 20)
  enter($(tab), 0); rise($('tabs'), -14); rise($('foot'), 24)
}
let wasLogin = ''
addEventListener('beta', () => {
  if (beta.login === 'ok' && wasLogin !== 'ok') {
    wasLogin = 'ok'; drawGate()
    load().then(ok => { if (ok && !cfg.hive) show('settings'); if (ok) arrive() })
  }
  wasLogin = beta.login
  draw()
})

function button(key, label, f, off, kind, icon) {
  const b = el('button', {type: 'button', disabled: !!off, className: kind || '', onclick: f}, icon ? ico(icon) : '', label)
  b.dataset.key = key
  return b
}

// fill перерисовывает кусок страницы, только когда он поменялся, и возвращает фокус на ту же кнопку.
const was = {}
function fill(id, state, make) {
  const is = JSON.stringify(state)
  if (was[id] === is) return
  was[id] = is
  const box = $(id), focus = box.contains(document.activeElement) && document.activeElement.dataset.key
  const kids = make().filter(Boolean)
  moving(box, () => box.replaceChildren(...kids))
  drop.check()
  if (focus) box.querySelector(`[data-key="${CSS.escape(focus)}"]`)?.focus({preventScroll: true})
}

// choice — ряд кнопок, из которых нажата одна.
function choice(title, key, value, options, put, off, note) {
  return el('div', {className: 'choice', role: 'group', ariaLabel: title?.textContent || title || null}, title && (title.nodeType ? title : el('span', {textContent: title})), el('div', {}, ...options.map(([v, label, icon]) => {
    const b = button(key + v, label, () => put(v), off || !online, '', icon)
    b.setAttribute('aria-pressed', v === value)
    return b
  })), note ? el('small', {textContent: note}) : '')
}

// --- фарм ---

// Какие цветы растут на поле.
const kinds = [
  ['Синие', 'b', ['Blue Flower', 'Bamboo', 'Pine Tree', 'Stump']],
  ['Красные', 'r', ['Mushroom', 'Strawberry', 'Rose', 'Pepper']],
  ['Белые', 'w', ['Sunflower', 'Dandelion', 'Spider', 'Pineapple', 'Pumpkin', 'Coconut']],
  ['Смешанные', 'm', ['Clover', 'Cactus', 'Mountain Top']],
]

// Очередь: поля, по которым ходит макрос. Одно поле и несколько отличаются только их числом.
const queue = () => plan().map(r => r.name)
const pending = () => cfg.field && !routeOf(cfg.field) ? cfg.field : '' // выбрано, но пути до него ещё нет
function queued(names, wait = '') {
  if (names.length > 1 || names.length && wait) return {many: true, routes: names.map(n => routeOf(n).id), field: wait || names[0]}
  return {many: false, routes: names.map(n => routeOf(n).id), field: names[0] || wait}
}
function addField(name) {
  adding = false
  const q = queue()
  if (routeOf(name)) { if (q.includes(name)) { open = name; draw() } else save(queued([...q, name], pending())) } else save(queued(q, name))
}
function dropField(name) {
  open = ''
  save(name === pending() ? queued(queue()) : queued(queue().filter(n => n !== name), pending()))
}
const minutes = name => cfg.perField[name]?.min || cfg.maxMin
const strip = name => kinds.some(k => k[2].includes(name)) ? `url(fields/${name.toLowerCase().replaceAll(' ', '-')}.jpg)` : ''

function drawFields() {
  const q = queue(), wait = pending(), now = state.mode === 'run' ? state.field : '', off = busy() || !online
  if (!dragging) fill('queue', [q, wait, now, open, cfg.perField, cfg.pattern, cfg.size, cfg.maxMin, cfg.tokens, routes, off, online], () => q.length || wait ? [...q, ...wait ? [wait] : []].map(name => fieldRow(name, name === now, name === wait, q.length > 1, off))
    : [el('p', {className: 'empty'}, el('b', {textContent: 'Где фармить?'}), 'Добавь поле. Если полей несколько, макрос ходит по ним по очереди.')])
  // время идёт каждую секунду, поэтому строка из-за него не пересобирается
  const row = now && $('queue').querySelector('[data-now]')
  if (row) {
    const on = state.fieldMax > 0
    row.querySelector('.fill').style.width = on ? Math.min(100, state.fieldSec / state.fieldMax * 100) + '%' : 0
    text(row.querySelector('.time'), on ? clock(Math.max(0, state.fieldMax - state.fieldSec)) : minutes(now) + ' мин')
  }
  fill('add', [adding, q, wait, routes, online], () => adding ? [picker(q, wait)] : [button('add', 'Добавить поле', () => { adding = true; draw(); $('add').scrollIntoView({block: 'nearest'}) }, !online, 'add', 'plus')])

  const s = state, any = s.made > 0 || s.mode === 'run'
  $('sum').hidden = !any || adding
  if (any) fill('sum', [s.made, s.perHour, clock(s.mode === 'run' ? s.runSec : s.farmSec + s.hiveSec), s.graph], () => [
    ['Мёд в час', s.perHour ? big(s.perHour) : 'считаю'], ['За сессию', big(s.made || 0)], ['Работает', clock(s.mode === 'run' ? s.runSec : s.farmSec + s.hiveSec)],
  ].map(([n, x]) => { const [num, unit] = x.split(' '); return el('p', {}, n, el('b', {}, num, unit ? el('small', {textContent: ' ' + unit}) : '')) }).concat(chart(s.graph || [])))
  if (any) for (const [i, v] of [s.perHour, s.made || 0].entries()) {
    const b = $('sum').children[i]?.querySelector('b')
    if (b && v) count(b.firstChild, 'sum' + i, v, x => { const [num, unit] = big(x).split(' '); if (unit === big(v).split(' ')[1]) b.firstChild.data = num })
  }
}

function chart(v) {
  const s = document.createElementNS(svg, 'svg')
  s.setAttribute('viewBox', '0 0 300 58'); s.setAttribute('preserveAspectRatio', 'none'); s.setAttribute('aria-hidden', 'true')
  if (v.length < 3) return s
  const top = Math.max(...v, 1), at = v.map((y, i) => [i * 300 / (v.length - 1), 54 - y / top * 48])
  let d = `M${at[0]}`
  at.slice(1).forEach((p, i) => { const m = (at[i][0] + p[0]) / 2; d += `C${m} ${at[i][1]} ${m} ${p[1]} ${p}` })
  for (const [path, cls] of [[d + 'V58H0z', 'under'], [d, 'over']]) {
    const e = document.createElementNS(svg, 'path')
    e.setAttribute('d', path); e.setAttribute('class', cls)
    s.append(e)
  }
  return s
}

function fieldRow(name, here, none, many, off) {
  const own = cfg.perField[name] || {}, def = natro.fields[name] || {}, pattern = own.pattern || cfg.pattern, opened = open === name && !none
  const look = el('div', {className: 'look'}), what = pattern === 'natro' ? def.pattern || 'Змейка' : patternName(pattern)
  look.style.backgroundImage = strip(name)
  const head = el('div', {className: 'head'}, look, el('div', {className: 'fill'}))
  if (many && !none) {
    const g = button('grip ' + name, '', null, !online, 'grip', 'grip')
    g.setAttribute('aria-label', `${name}: стрелками вверх и вниз поменять очередь`)
    g.onpointerdown = e => { if (e.button === 0) dragRow(row, e) }
    g.onkeydown = e => {
      const q = queue(), i = q.indexOf(name), to = i + ({ArrowUp: -1, ArrowDown: 1}[e.key] || 0)
      if (to === i || to < 0 || to >= q.length) return
      e.preventDefault(); q.splice(i, 1); q.splice(to, 0, name); save(queued(q, pending()))
    }
    head.append(g)
  }
  head.append(fieldPic(name), el('p', {}, el('b', {textContent: name}), el('span', {textContent: none ? 'Пути сюда ещё нет' : (cfg.tokens ? 'Токены, ' : '') + what})))
  if (none) {
    head.append(el('span', {className: 'end'}, button('drop ' + name, 'Убрать', () => dropField(name), !online)))
  } else {
    head.append(el('span', {className: 'time', textContent: minutes(name) + ' мин'}))
    const b = button('edit ' + name, '', () => { open = opened ? '' : name; draw() }, !online, 'round', 'edit')
    b.setAttribute('aria-label', `${name}: настройки поля`)
    b.setAttribute('aria-expanded', opened)
    head.append(b)
  }
  const row = el('div', {className: 'bed'}, head)
  row.dataset.name = name
  row.dataset.mv = 'bed ' + name
  if (here) row.dataset.now = ''
  if (none) row.dataset.none = ''
  if (opened) {
    const put = patch => save({perField: {...cfg.perField, [name]: {...own, ...patch}}})
    const n = el('input', {type: 'number', min: 1, max: 600, value: minutes(name), disabled: !online})
    n.dataset.key = 'min'
    n.setAttribute('aria-label', 'Сколько минут стоять на поле')
    n.onchange = () => put({min: Math.min(600, Math.max(1, Math.round(n.valueAsNumber) || cfg.maxMin))})
    const walks = pattern === 'natro' ? def.id : pattern, still = walks === 'stationary', loc = own.loc || def.loc || 'середина'
    const more = el('div', {className: 'more'},
      patternPick(walks, def, v => put({pattern: v === (cfg.pattern === 'natro' ? def.id : cfg.pattern) ? '' : v})),
      still ? '' : choice('Размер рисунка', 'size', own.size || def.size, range(1, 5).map(([n]) => [n, sizes[n]]), v => put({size: v === def.size ? 0 : v})),
      still || !isNatro(pattern) ? '' : choice('Ширина рисунка, повторов', 'reps', own.reps || def.reps, range(1, 9), v => put({reps: v === def.reps ? 0 : v})),
      still || !isNatro(pattern) ? '' : choice('В какую сторону', 'flip', own.flip || (def.flip ? 1 : -1), [[-1, 'Обычно'], [1, 'Зеркально']], v => put({flip: v === (def.flip ? 1 : -1) ? 0 : v})),
      el('div', {className: 'choice'}, el('span', {textContent: 'Место спринклера'}), dropButton('loc', 'Место спринклера', [pic('sprinkler'), el('span', {textContent: upper(loc)})], () => placeMenu(loc, v => put({loc: v === (def.loc || 'середина') ? '' : v})))),
      loc === 'середина' ? '' : choice('Как далеко от середины', 'dist', own.dist || def.dist, range(1, 10), v => put({dist: v === def.dist ? 0 : v})),
      el('div', {className: 'choice'}, el('span', {textContent: 'Самое большее на поле, минут'}), el('span', {className: 'every'}, choice('', 'min', minutes(name), [5, 10, 20, 30].map(m => [m, String(m)]), v => put({min: v})), n)),
      el('p', {className: 'row'}, button('path', 'Проверить дорогу', () => tryRoute(back(name)), !online || busy(), '', 'walk'), button('drop', 'Убрать из очереди', () => dropField(name), !online, '', 'del')))
    more.dataset.mv = 'more ' + name
    row.append(more)
  }
  return row
}

let dragging = false
function dragRow(row, start) {
  const list = row.parentNode, names = queue(), rows = [...list.children].slice(0, names.length)
  for (const a of list.getAnimations({subtree: true})) a.finish()
  const from = rows.indexOf(row), boxes = rows.map(r => r.getBoundingClientRect())
  let to = from
  start.preventDefault()
  dragging = true
  row.classList.add('held')
  document.body.classList.add('dragging')
  const move = e => {
    const dy = e.clientY - start.clientY, mid = boxes[from].top + boxes[from].height / 2 + dy
    to = rows.reduce((n, _, i) => n + (i !== from && mid > boxes[i].top + boxes[i].height / 2 ? 1 : 0), 0)
    row.style.transform = `translateY(${dy}px)`
    rows.forEach((r, i) => { if (i !== from) r.style.transform = `translateY(${i > from && i <= to ? -boxes[from].height - 8 : i < from && i >= to ? boxes[from].height + 8 : 0}px)` })
  }
  const end = e => {
    removeEventListener('pointermove', move); removeEventListener('pointerup', end); removeEventListener('pointercancel', end)
    document.body.classList.remove('dragging')
    dragging = false
    was.queue = ''
    if (e.type === 'pointerup' && to !== from) { names.splice(to, 0, ...names.splice(from, 1)); save(queued(names, pending())) } else draw()
  }
  addEventListener('pointermove', move); addEventListener('pointerup', end); addEventListener('pointercancel', end)
}

function picker(q, wait) {
  return el('div', {className: 'picker'},
    el('div', {className: 'bar2'}, el('h2', {textContent: 'Какое поле добавить?'}), button('close', 'Закрыть', () => { adding = false; draw() })),
    el('div', {className: 'beds'}, ...kinds.map(([title, kind, names]) => el('section', {className: 'k-' + kind}, el('h3', {textContent: title}), ...names.map(name => {
      const b = button('f ' + name, '', () => addField(name), !online, 'field'), has = q.includes(name) || name === wait
      b.append(fieldPic(name), el('b', {textContent: name}), has ? ico('ok') : '')
      if (!routeOf(name)) b.dataset.none = ''
      if (has) b.dataset.has = ''
      b.title = has ? 'Уже в очереди' : routeOf(name) ? 'Путь есть' : 'Пути ещё нет'
      return b
    })))))
}

const sizes = ['', 'XS', 'S', 'M', 'L', 'XL']
const isNatro = p => p === 'natro' || natro.patterns.some(([id]) => id === p)
const patternName = p => (patternsList.find(q => q[0] === p) || natro.patterns.find(q => q[0] === p) || ['', p])[1]

const patternsList = [['smart', 'Умный', 'smart'], ['star', 'Звезда', 'star']]

// patternPick — рисунок ходьбы: умный первым отдельной кнопкой с меткой, остальные рядом списком.
function patternPick(value, def, put) {
  const smart = value === 'smart', rest = [...natro.patterns, ...patternsList.slice(1)]
  const b = button('smart', '', () => put('smart'), !online, 'best')
  b.setAttribute('aria-pressed', smart)
  b.append(ico('smart'), el('span', {}, el('b', {}, el('span', {textContent: 'Умный'}), el('span', {className: 'tag', textContent: 'Рекомендуется'})), el('small', {textContent: 'Сам идёт туда, где отросла пыльца и появляются токены.'})))
  const list = dropButton('pattern', 'Другой рисунок ходьбы', smart ? [el('span', {textContent: 'Выбрать другой'})] : [walkShape(value), el('span', {textContent: patternName(value)})], () => walkMenu(rest, value, put))
  return el('div', {className: 'walks'}, el('span', {textContent: 'Рисунок ходьбы'}), el('div', {}, b, list))
}
// --- улей ---

function drawHive() {
  const off = busy() || !online, n = cfg.hive
  fill('hives', [n, off], () => [1, 2, 3, 4, 5, 6].map(i => {
    const b = button('hive' + i, String(i), () => save({hive: i}), off)
    b.setAttribute('aria-pressed', i === n)
    b.setAttribute('aria-label', `Улей ${i}`)
    return b
  }))
}

const back = name => backs[name]?.id
function draw() {
  drawGate()
  drawFresh()
  if (!online) { $('say').hidden = false; $('say').dataset.tone = 'broken'; $('acts').replaceChildren(); actsAre = ''; text($('title'), 'Программа закрыта'); text($('sub'), 'Запусти Tabby Macro снова.') }
  drawWho()
  if (!cfg || beta.login !== 'ok' || !$('nogame').hidden || !$('setup').hidden) return
  $('forOwner').hidden = !owner()
  if (tab === 'check' && !owner()) tab = 'help'
  const at = $('tabs').querySelector('[aria-current=page]')
  const lit = tab === 'check' ? 'help' : tab // супер-чек открывается из помощи, своей кнопки наверху у него нет
  if (at?.dataset.tab !== lit) {
    const old = at?.getBoundingClientRect()
    for (const b of $('tabs').querySelectorAll('[data-tab]')) b.setAttribute('aria-current', b.dataset.tab === lit ? 'page' : 'false')
    if (old) glide($('tabs').querySelector('[aria-current=page]'), old)
  }
  for (const [id] of [...tabs, ...aside, ['check']]) $(id).hidden = id !== tab
  for (const id in chores) $('tabs').querySelector(`[data-tab=${id}]`).toggleAttribute('data-busy', state.errand === id)
  drawStatus()
  if (tab === 'farm') drawFields()
  if (chores[tab]) drawChore(tab)
  if (tab === 'tokens') drawTokens()
  if (tab === 'log') drawLog()
  if (tab === 'check') drawCheck()
  if (tab !== 'settings') return
  drawHive()
  $('learning').hidden = !owner()
  $('learn').checked = cfg.learn ? cfg.learn === 'on' : !state.shared
  fill('sell', [cfg.balloon, cfg.balloonMin, online], () => {
    const timer = cfg.balloon === 'timer', n = el('input', {type: 'number', min: 1, max: 600, value: cfg.balloonMin, disabled: !online})
    n.dataset.key = 'balloonMin'
    n.setAttribute('aria-label', 'Раз в сколько минут сдавать шар')
    n.onchange = () => { n.value = Math.min(600, Math.max(1, Math.round(n.valueAsNumber) || 10)); save({balloonMin: +n.value}) }
    return [choice(el('span', {className: 'with'}, pic('balloon'), 'Сдавать шар у улья'), 'sell', cfg.balloon, [['timer', 'По времени'], ['always', 'Всегда'], ['never', 'Никогда']], v => save({balloon: v})),
      timer && el('div', {className: 'every'}, choice('', 'every', cfg.balloonMin, [5, 10, 15, 30, 60].map(m => [m, String(m)]), v => save({balloonMin: v})), n, 'мин'),
      el('small', {textContent: {timer: 'В остальное время сдаёт только рюкзак и сразу идёт на поле.', always: 'Каждый раз стоит у улья, пока шар не пропадёт. Большой шар сдаётся долго.', never: 'Сдаёт только рюкзак и сразу идёт на поле.'}[cfg.balloon]})]
  })
  fill('sprinklers', [cfg.sprinkler, cfg.sprCount, online], () => [
    choice(el('span', {className: 'with'}, pic('sprinkler'), 'В каком слоте спринклер'), 'spr', cfg.sprinkler, [[0, 'Нет'], ...range(1, 7)], v => save({sprinkler: v})),
    cfg.sprinkler > 0 && choice('Сколько спринклеров ставить', 'cnt', cfg.sprCount, range(1, 4), v => save({sprCount: v}))])
}

// --- настройки ---

const range = (a, b) => Array.from({length: b - a + 1}, (_, i) => [a + i, String(a + i)])

// Язык переводит вся страница, поэтому она открывается заново, на той же вкладке.
async function speak(to) {
  if (to === lang) return
  const v = await post('lang', {lang: to})
  if (v.error) return toast(upper(v.error), true)
  sessionStorage.setItem('tab', tab)
  location.reload()
}
const tongues = () => [['ru', 'Русский', 'ru'], ['en', 'English', 'en']]
fill('gateLang', [], () => tongues().map(([id, name, flag]) => {
  const b = button('lang' + id, name, () => speak(id), false, '', flag)
  b.setAttribute('aria-pressed', id === lang)
  return b
}))

function fillForm() {
  fill('tongue', [online], () => [choice('Язык', 'lang', lang, tongues(), speak)])
  $('learn').onchange = e => save({learn: e.target.checked ? 'on' : 'off'})
  $('moves').checked = move.want
  $('moves').onchange = e => { move.want = e.target.checked }
  fill('how', [cfg.onFoot, online], () => [choice('Как добираться до полей', 'how', cfg.onFoot, [[false, 'С пушки'], [true, 'Пешком']], v => save({onFoot: v}))])
  for (const e of $('cfg').elements) {
    if (!e.name || e === document.activeElement && e.type === 'number') continue
    if (e.type === 'radio') { e.checked = e.value === String(cfg[e.name]); continue }
    if (e.type === 'checkbox') { e.checked = cfg[e.name]; e.onchange = () => save({[e.name]: e.checked}); continue }
    e.value = cfg[e.name]
    e.onchange = () => {
      if (isNaN(e.valueAsNumber)) { e.value = cfg[e.name]; return }
      const v = Math.min(+e.max, Math.max(+e.min, e.valueAsNumber))
      e.value = e.name === 'speed' ? v : Math.round(v)
      save({[e.name]: +e.value})
    }
  }
  const bag = $('bagFull'), out = () => { $('bagOut').textContent = bag.value + '%'; bag.style.setProperty('--at', (bag.value - bag.min) / (bag.max - bag.min)) }
  bag.oninput = out; out()
  // Забытый фокус опасен: случайная клавиша увела бы макрос домой почти с пустым рюкзаком.
  bag.onpointerup = () => bag.blur()
  bag.onkeydown = e => { if (['Home', 'End', 'PageUp', 'PageDown'].includes(e.key)) e.preventDefault() }
  if ($('slots').contains(document.activeElement)) return
  $('slots').replaceChildren(...cfg.slots.map((s, i) => {
    const c = el('input', {type: 'checkbox', checked: s.on}), n = el('input', {type: 'number', min: 1, max: 86400, value: s.sec})
    n.setAttribute('aria-label', `Слот ${i + 1}, раз во сколько секунд`)
    const put = x => save({slots: cfg.slots.map((o, j) => j === i ? {...o, ...x} : o)})
    c.onchange = () => put({on: c.checked})
    n.onchange = () => { n.value = Math.min(86400, Math.max(1, Math.round(n.valueAsNumber) || 60)); put({sec: +n.value}) }
    return el('div', {}, el('label', {}, c, `Слот ${i + 1}`), n)
  }))
}
$('cfg').onsubmit = e => e.preventDefault()

// --- проверка экрана ---

async function look() {
  show('help')
  $('look').disabled = true
  text($('lookText'), 'Смотрю на игру.')
  const v = await post('look')
  $('look').disabled = false
  $('shot').hidden = !v.found || !!v.error
  if (!$('shot').hidden) $('shot').src = '/api/shot?' + Date.now()
  text($('lookText'), v.error ? upper(v.error) : v.bagSeen ? `Вижу игру, окно ${v.w} на ${v.h}. Рюкзак заполнен на ${Math.round(v.bag * 100)}%.`
    : `Вижу окно ${v.w} на ${v.h}, но рюкзак вверху экрана не нашёл. Скинь этот снимок: он лежит в папке макроса, файл «проверка.png».`)
}
$('look').onclick = look
$('folder').onclick = () => post('folder')

// --- клавиши и живое состояние ---

addEventListener('keydown', e => {
  if (!['F1', 'F2', 'F3'].includes(e.key)) return
  e.preventDefault()
  if (e.repeat || !cfg || !online) return
  if (e.key === 'F1' && !busy() && plan().length) start()
  if (e.key === 'F2' && state.phase === 'you') finish()
  // пауза во время фарма тут не нужна: F2 макрос слышит сам, а второе нажатие отсюда её сразу снимало
  if (e.key === 'F3' && busy()) stop()
})

function hear(s) {
  const was = state
  state = s; online = true
  beta.hear(s)
  if (beta.login !== 'ok') return draw()
  if (s.mode !== 'idle') { refusal = ''; hushed = '' }
  if (s.rev !== was.rev) load()
  else draw()
}

function listen() {
  const live = new EventSource('/api/live')
  live.onmessage = e => hear(JSON.parse(e.data))
  live.onopen = () => { if (!online) { online = true; load() } }
  live.onerror = () => { online = false; draw() }
}
listen()
setTimeout(draw, 600) // если программа не ответила, окно скажет об этом
