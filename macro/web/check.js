// Супер-чек: макрос проверяет в игре всё, что умеет. Открывается из «Помощи», сам отчёт приходит в state.super, см. super.go.
const checkGroups = [['main', 'Основа', 10], ['fields', 'Поля', 25], ['planters', 'Плантеры', 3], ['collect', 'Сбор', 25], ['quests', 'Квесты', 12]] // и сколько минут занимает
const checkWant = {groups: checkGroups.map(g => g[0]), min: 0, spend: false}
let checkNew = false // отчёт уже есть, но человек хочет запустить ещё раз

const checkState = r => r.ok && r.bad ? 'some' : r.bad ? 'bad' : r.ok ? 'ok' : r.later ? 'later' : r.skip ? 'skip' : ''
const checkDecks = [
  ['bad', 'Не работает', ''], ['some', 'Через раз', 'то получается, то нет'], ['ok', 'Работает', ''],
  ['later', 'Проверить не вышло', 'рано, закрыто или никого нет, это не поломка'], ['', 'Ещё не проверено', ''], ['skip', 'Пропущено', ''],
]

function checkRow(r) {
  const state = checkState(r), key = 'check ' + r.id, open = opened === key
  const count = r.ok + r.bad > 1 ? `${r.ok} из ${r.ok + r.bad}` : ''
  const right = r.shot ? button('shot ' + r.id, 'Снимок', () => { opened = open ? '' : key; draw() }, !online) : count
  const row = thing({key, img: r.img, name: r.name, note: r.now ? 'Проверяю прямо сейчас' : [r.shot && count, r.note].filter(Boolean).join(' · '), right, now: r.now})
  row.dataset.check = state
  if (r.shot) row.querySelector('button').setAttribute('aria-expanded', open)
  if (r.shot && open) {
    row.dataset.open = ''
    row.append(el('div', {className: 'more'}, el('img', {className: 'proof', alt: 'Что было на экране, когда не вышло', src: `/api/super/shot?id=${encodeURIComponent(r.id)}&n=${r.bad}`})))
  }
  return row
}

const checkText = s => checkDecks.map(([id, title]) => [title, s.rows.filter(r => checkState(r) === id)]).filter(d => d[1].length)
  .map(([title, rows]) => `${title}:\n` + rows.map(r => `- ${r.name}${r.note ? ': ' + r.note : ''}`).join('\n')).join('\n\n')

async function startCheck(want) {
  const v = await act('super', want)
  if (v.error) return toast(upper(v.error), true)
  checkNew = false; opened = ''
  draw()
}

function checkForm() {
  const w = checkWant, all = checkGroups.filter(g => w.groups.includes(g[0])), min = all.reduce((n, g) => n + g[2], 0)
  const flip = id => { w.groups = w.groups.includes(id) ? w.groups.filter(g => g !== id) : [...w.groups, id]; draw() }
  const what = el('div', {className: 'choice', role: 'group', ariaLabel: 'Что проверять'}, el('span', {textContent: 'Что проверять'}), el('div', {}, ...checkGroups.map(([id, name]) => {
    const b = button('what ' + id, name, () => flip(id), !online)
    b.setAttribute('aria-pressed', w.groups.includes(id))
    return b
  })))
  return [
    tuning('Что и сколько проверять',
      what,
      choice('Сколько времени', 'long', w.min, [[0, 'Один проход'], [60, '1 час'], [180, '3 часа'], [-1, 'Пока не остановлю']], v => { w.min = v; draw() }, false,
        w.min ? 'Повторяет проверку по кругу. Начинает с того, что не вышло в прошлый раз.' : `Займёт около ${min} мин. Что не вышло, пробует ещё раз.`),
      el('label', {className: 'line'}, el('span', {}, 'Можно тратить', el('small', {textContent: ' мёд и снежинки на Memory Match, один Gumdrops, одну чернику и пропуск к муравьям'})), tickbox('spend', w.spend, on => { w.spend = on; draw() }))),
    el('p', {className: 'note', textContent: 'Встань у своего улья с пустым рюкзаком: проверка начинается с ресета. Она ставит плантер и через минуту забирает его, собирает готовые раздатчики, сдаёт готовые квесты и берёт новые. Твои настройки не меняет.'}),
    el('p', {className: 'row'},
      button('go', 'Начать супер-чек', () => startCheck(w), !online || busy() || !w.groups.length, 'main', 'play'),
      state.super ? button('back', 'К отчёту', () => { checkNew = false; draw() }, false, 'quiet') : ''),
  ]
}

function drawCheck() {
  const s = state.super, runs = busy() && s && !s.end, form = !s || checkNew && !runs
  const rest = s && s.rows.some(r => !r.skip && !r.shut && checkState(r) !== 'ok') // есть что допроверить
  sheet('check', [s, runs, form, busy(), checkWant], () => {
    const top = el('div', {className: 'bar2'}, el('h2', {textContent: 'Супер-чек'}),
      form || runs ? '' : button('copy', 'Скопировать отчёт', () => navigator.clipboard.writeText(checkText(s)).then(() => toast('Отчёт скопирован'), () => toast('Скопировать не вышло', true)), !online, '', 'log'),
      form || runs ? '' : button('new', 'Проверить заново', () => { checkNew = true; draw() }, !online || busy(), rest ? '' : 'main', rest ? '' : 'play'),
      form || runs || !rest ? '' : button('rest', 'Допроверить остальное', () => startCheck({groups: s.groups, min: 0, spend: s.spend, rest: true}), !online || busy(), 'main', 'play'),
      button('help', 'Назад', () => show('help'), false, 'quiet'))
    if (form) return [top, ...checkForm()]
    const n = {}
    for (const r of s.rows) { const id = checkState(r); n[id] = (n[id] || 0) + 1 }
    const count = (id, label) => el('span', {className: 'tally'}, el('b', {textContent: n[id] || 0}), label)
    const sum = el('section', {className: 'verdict'},
      el('p', {}, el('b', {textContent: runs ? `Проход ${s.round}, шаг ${Math.min(s.done + 1, s.of)} из ${s.of}` : s.end || 'Прервана: программу закрыли'}), el('span', {textContent: `${Math.max(1, Math.round(s.sec / 60))} мин`})),
      el('div', {className: 'tallies'}, count('ok', 'работает'), count('bad', 'не работает'), count('some', 'через раз'), count('later', 'проверить не вышло')))
    if (runs) { const f = el('div', {className: 'fill'}); f.style.width = s.done / Math.max(1, s.of) * 100 + '%'; sum.prepend(f) }
    return [
      top, sum,
      s.pot && !runs && el('p', {className: 'note', textContent: 'Плантер проверки остался на поле ' + s.pot.field + '. Следующая проверка заберёт его первым.'}),
      ...checkDecks.map(([id, title, note]) => { const rows = s.rows.filter(r => checkState(r) === id); return rows.length ? deck(title, note, rows.map(checkRow)) : '' }),
    ]
  })
}
