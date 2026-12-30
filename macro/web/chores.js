// Общий вид вкладок с делами: «Плантеры», «Сбор», «Квесты». Каждая вкладка рисует себя сама в своём файле, но только из этих
// частей, чтобы все три выглядели одинаково.
//
//   chores.planters = {
//     draw: () => sheet('planters', [cfg.planters, state.planters], () => [
//       master({img: 'planter', name: 'Ставить плантеры', note: 'Одна строка, что делает макрос.', on: …, put: on => save(…)}),
//       ...cfg.planters.on ? [
//         deck('Beesmas', 'до 15 января', [thing({…}), thing({…})]),
//         tuning('Как собирать', choice(…), pick(…)),
//       ] : [],
//     ]),
//   }
//
// Вкладка появляется в меню, как только её файл записал себя в chores. Выключенное дело показывает один master и ничего больше.
const chores = {}
let opened = '' // ключ строки, у которой открыты настройки

// sheet перерисовывает вкладку, только когда поменялось то, от чего она зависит. Время в deps не класть: его ведёт tick. Какая строка открыта и есть ли связь, учтёт сама.
const sheet = (id, deps, make) => fill(id, [deps, opened, online], () => { $(id).className = 'tab chores'; return make() })

// tickbox — выключатель. label нужен тем, кто не видит экрана.
function tickbox(key, on, put, label) {
  const box = el('input', {type: 'checkbox', checked: !!on, disabled: !online, onchange: () => put(box.checked)})
  box.dataset.key = key
  if (label) box.setAttribute('aria-label', label)
  return box
}

// master — главный выключатель вкладки, всегда первый.
const master = ({img, name, note, on, put}) => el('label', {className: 'master'}, pic(img), el('span', {}, el('b', {textContent: name}), el('small', {textContent: note})), tickbox('master', on, put))

// deck — раздел: заголовок, короткое пояснение и строки в две колонки.
const deck = (title, note, rows) => el('section', {className: 'deck'}, title ? el('h2', {textContent: title + ' '}, note ? el('small', {textContent: note}) : '') : '', el('div', {className: 'things'}, ...rows))

// tuning — раздел с настройками: choice, pick и строки label.line.
const tuning = (title, ...kids) => el('section', {className: 'deck'}, el('h2', {textContent: title}), el('div', {className: 'tuning'}, ...kids))

// thing — одна строка: раздатчик, плантер, медведь. Всё, кроме key, img и name, можно не давать.
//   note  — вторая строка: что даёт или где стоит
//   on, put — выключатель справа
//   at    — когда будет готово, мс (Date.now()). Само считает «через 2 ч 10 мин», а потом пишет ready
//   ready — слово, когда время вышло, обычно «Готово»
//   right — своё вместо времени: текст или кнопка
//   done  — от 0 до 1: сколько сделано, строка наполняется мёдом, как поле на вкладке «Поля»
//   now   — макрос занят этим прямо сейчас
//   more  — массив с настройками: появится кнопка с карандашом, под ней они и откроются. Открыта всегда только одна

function thing({key, img, name, note, on, put, at, ready = 'Готово', right, done, now, more}) {
  const head = el('div', {className: 'head'}), off = put && !on
  if (done >= 0) { const f = el('div', {className: 'fill'}); f.style.width = Math.min(1, done) * 100 + '%'; head.append(f) }
  head.append(img.nodeType ? img : pic(img), el('p', {}, el('b', {textContent: name}), note ? el('span', {textContent: note}) : ''))
  if (right) head.append(el('span', {className: 'when'}, right))
  else if (at && !off) {
    const t = el('span', {className: 'when'})
    t.dataset.at = at; t.dataset.ready = ready
    tick(t)
    head.append(t)
  }
  const open = more && !off && opened === key
  if (more && !off) {
    const b = button('open ' + key, '', () => { opened = open ? '' : key; draw() }, !online, 'round', 'edit')
    b.setAttribute('aria-label', name + ': настройки'); b.setAttribute('aria-expanded', !!open)
    head.append(b)
  }
  if (put) head.append(tickbox('on ' + key, on, put, name))
  const row = el('div', {className: 'thing'}, head)
  row.dataset.mv = 'thing ' + key
  if (off) row.dataset.off = ''
  if (now) row.dataset.now = ''
  if (open) { row.dataset.open = ''; row.append(el('div', {className: 'more'}, ...more.filter(Boolean))) }
  return row
}

// blank — вкладке пока нечего показать.
const blank = (title, text) => el('p', {className: 'empty'}, el('b', {textContent: title}), text)

// --- время ---

const span = ms => { const m = Math.ceil(ms / 6e4), h = Math.floor(m / 60); return h >= 24 ? `${Math.floor(h / 24)} д ${h % 24} ч` : h ? `${h} ч ${two(m % 60)} мин` : `${m} мин` }
function tick(t) {
  const left = t.dataset.at - Date.now()
  text(t, left > 0 ? 'через ' + span(left) : t.dataset.ready)
  t.classList.toggle('ready', left <= 0)
}
function drawChore(id) {
  chores[id].draw()
  for (const t of $(id).querySelectorAll('[data-at]')) tick(t)
}
setInterval(() => { if (chores[tab]) for (const t of $(tab).querySelectorAll('[data-at]')) tick(t) }, 10000)
