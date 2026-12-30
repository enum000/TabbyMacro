// Свои открывающиеся меню вместо системных списков. Кнопка живёт в странице, а само меню лежит поверх неё отдельно,
// поэтому перерисовка страницы его не закрывает и край раздела не обрезает.
const drop = {
  key: '', box: null,
  anchor: () => document.querySelector(`[data-key="${CSS.escape(drop.key)}"]`),

  // toggle — make рисует содержимое меню. Пункты в нём: role="option", ходят по ним стрелками.
  toggle(key, title, make) {
    const was = drop.key
    drop.close(false)
    if (was === key) return
    drop.key = key
    drop.box = el('div', {className: 'drop', role: 'listbox', ariaLabel: title}, make())
    drop.box.onkeydown = drop.keys
    document.body.append(drop.box)
    drop.check()
    queueMicrotask(() => { // к этому времени надписи уже переведены, и размер настоящий
      if (!drop.box) return
      drop.place()
      const all = drop.items(), on = all.find(o => o.ariaSelected === 'true') || all[0]
      on.tabIndex = 0
      on.focus({preventScroll: true})
      on.scrollIntoView({block: 'nearest'})
      const y = drop.box.dataset.up === undefined ? -8 : 8
      play(drop.box, [{opacity: 0, transform: `translateY(${y}px) scale(.97)`}, {opacity: 1, transform: 'none'}], 260)
    })
  },

  items: () => [...drop.box.querySelectorAll('[role=option]')],

  place() {
    const a = drop.anchor().getBoundingClientRect(), b = drop.box, gap = 6, edge = 10
    b.style.maxHeight = ''
    const below = innerHeight - a.bottom - gap - edge, above = a.top - gap - edge, up = b.offsetHeight > below && above > below
    b.style.maxHeight = Math.max(120, up ? above : below) + 'px'
    b.toggleAttribute('data-up', up)
    b.style.left = Math.max(edge, Math.min(a.left, innerWidth - b.offsetWidth - edge)) + 'px'
    b.style.top = Math.max(edge, up ? a.top - gap - b.offsetHeight : a.bottom + gap) + 'px'
  },

  close(back = true) {
    if (!drop.box) return
    const a = drop.anchor()
    drop.box.remove()
    drop.box = null; drop.key = ''
    a?.setAttribute('aria-expanded', 'false')
    if (back) a?.focus({preventScroll: true})
  },

  // check — после перерисовки: кнопка могла пропасть или выключиться.
  check() {
    if (!drop.box) return
    const a = drop.anchor()
    if (!a || a.disabled || !a.getClientRects().length) return drop.close(false)
    a.setAttribute('aria-expanded', 'true')
  },

  keys(e) {
    const all = drop.items(), at = all.indexOf(document.activeElement), wide = +getComputedStyle(drop.box).getPropertyValue('--cols')
    const col = at % wide, step = {ArrowLeft: at - 1, ArrowRight: at + 1, ArrowUp: at - wide, ArrowDown: at + wide, Home: 0, End: all.length - 1}[e.key]
    let to = all[step]
    if (e.key === 'ArrowDown' && !to && at < all.length - 1 && Math.floor(at / wide) < Math.floor((all.length - 1) / wide)) to = all.at(-1)
    if (step === undefined && e.key.length === 1 && e.key !== ' ' && !e.ctrlKey && !e.altKey && !e.metaKey) { // буква ведёт к пункту на неё
      const is = o => (o.ariaLabel || o.textContent).trim().toLowerCase().startsWith(e.key.toLowerCase())
      to = [...all.slice(at + 1), ...all.slice(0, at + 1)].find(is)
    } else if (e.key === 'Tab') { e.preventDefault(); return drop.close() } else if (step === undefined) return
    e.preventDefault()
    if (!to) return
    for (const o of all) o.tabIndex = o === to ? 0 : -1
    to.focus({preventScroll: true})
    to.scrollIntoView({block: 'nearest'})
  },
}
addEventListener('pointerdown', e => { if (drop.box && !drop.box.contains(e.target) && !e.target.closest?.(`[data-key="${CSS.escape(drop.key)}"]`)) drop.close(false) }, true)
addEventListener('keydown', e => { if (drop.box && e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); drop.close() } }, true)
addEventListener('scroll', e => { if (drop.box && !drop.box.contains(e.target)) drop.close(false) }, true)
addEventListener('resize', () => drop.close(false))

// dropButton — кнопка, которая открывает меню. face — что на ней видно.
function dropButton(key, title, face, make) {
  const b = button(key, '', () => drop.toggle(key, title, make), !online, 'opens')
  b.append(...face, ico('down'))
  b.setAttribute('aria-label', `${title}: ${b.textContent}`)
  b.setAttribute('aria-haspopup', 'listbox')
  b.setAttribute('aria-expanded', drop.key === key)
  return b
}

function option(label, on, choose, ...kids) {
  const o = el('button', {type: 'button', role: 'option', ariaSelected: String(on), ariaLabel: label, tabIndex: -1, onclick: () => { drop.close(); if (!on) choose() }}, ...kids)
  return o
}

// walkShape — настоящая дорога рисунка: те же шаги, что пройдёт персонаж. Точка — откуда он начинает.
function walkShape(id) {
  const at = natro.shapes?.[id] || [0, 0], xs = at.filter((_, i) => i % 2 === 0), ys = at.filter((_, i) => i % 2)
  const left = Math.min(...xs), top = Math.min(...ys), w = Math.max(...xs) - left, h = Math.max(...ys) - top, k = 40 / Math.max(w, h, 1)
  const x = v => +(28 + (v - left - w / 2) * k).toFixed(1), y = v => +(28 + (v - top - h / 2) * k).toFixed(1)
  const s = document.createElementNS(svg, 'svg'), put = (tag, a) => { const e = document.createElementNS(svg, tag); for (const n in a) e.setAttribute(n, a[n]); s.append(e) }
  s.setAttribute('viewBox', '0 0 56 56'); s.setAttribute('class', 'shape'); s.setAttribute('aria-hidden', 'true')
  if (at.length > 2) put('path', {d: 'M' + xs.map((v, i) => x(v) + ' ' + y(ys[i])).join('L'), pathLength: 1})
  put('circle', {cx: x(0), cy: y(0), r: at.length > 2 ? 3.2 : 5})
  return s
}

// walkMenu — рисунки ходьбы плитками, на каждой её дорога.
const walkMenu = (rest, value, put) => el('div', {className: 'shapes'}, ...rest.map(([id, name]) => option(name, id === value, () => put(id), walkShape(id), el('span', {textContent: name}))))

// placeMenu — поле сверху: спринклер ставят туда, куда нажали.
const spots = ['вверх влево', 'вверх', 'вверх вправо', 'влево', 'середина', 'вправо', 'вниз влево', 'вниз', 'вниз вправо']
function placeMenu(value, put) {
  const say = el('p', {textContent: upper(value)})
  const plot = el('div', {className: 'plot'}, ...spots.map(id => {
    const o = option(upper(id), id === value, () => put(id), pic('sprinkler'))
    o.onpointerenter = o.onfocus = () => { say.textContent = upper(id) }
    return o
  }))
  plot.onpointerleave = () => { say.textContent = upper(value) }
  return el('div', {className: 'where'}, plot, say)
}

// pick — выбор плантера или поля: каждый пункт со своей картинкой из игры.
function pick(title, key, value, options, put) {
  const face = id => id in planterNames ? pic(id) : fieldPic(id)
  return el('div', {className: 'choice'}, el('span', {textContent: title}),
    dropButton(key, title, [face(value), el('span', {textContent: options.find(([v]) => v === value)?.[1] || value})],
      () => el('div', {className: 'goods'}, ...options.map(([id, label]) => option(label, id === value, () => put(id), face(id), el('span', {textContent: label}))))))
}
