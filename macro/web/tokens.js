// Вкладка «Токены»: собирать ли их, поворачивать ли камеру и какой важнее. Кто выше в списке, того макрос берёт первым.
let kindsOfTokens = []
let held = null // строка, которую сейчас тащат
const parts = [[2, 'Собирать', 'кто выше, тот важнее'], [1, 'Только если рядом', 'далеко за ними не бегает'], [0, 'Не брать', '']]
const levelOf = k => cfg.tokenLevel[k.id] ?? k.level

function drawTokens() {
  if (held) return // не перерисовываем список под рукой
  const box = $('tokens')
  box.className = cfg.tokens ? 'tab' : 'tab off'
  fill('tokens', [cfg.tokens, cfg.tokenCam, cfg.tokenLevel, cfg.tokenOrder, kindsOfTokens, state.tokens, online], () => {
    const tick = (key, label, note) => {
      const box = el('input', {type: 'checkbox', checked: cfg[key], disabled: !online, onchange: () => save({[key]: box.checked})})
      box.dataset.key = key
      return el('label', {className: 'tick'}, el('span', {}, el('b', {textContent: label}), el('small', {textContent: note})), box)
    }
    const top = [tick('tokens', 'Собирать токены', 'Макрос сворачивает к нужному токену, а потом идёт дальше по рисунку.')]
    if (!cfg.tokens) return [el('div', {className: 'switches'}, ...top)]
    top.push(tick('tokenCam', 'Поворачивать камеру', 'Смотрит с разных сторон, если токены закрыты шарами или облаками.'),
      el('p', {className: 'note', textContent: 'Перетаскивай токены мышкой. Макрос бежит к самому верхнему, до которого успевает, а остальные берёт по дороге.'}),
      button('tokreset', 'Вернуть обычный порядок', () => save({tokenOrder: [], tokenLevel: Object.fromEntries(kindsOfTokens.map(k => [k.id, k.level]))}), !online, 'quiet'))
    const list = el('div', {className: 'kinds'})
    for (const [level, name, note] of parts) {
      const head = el('h2', {textContent: name + ' '}, el('small', {textContent: note}))
      head.dataset.part = level
      list.append(head, ...cfg.tokenOrder.map(id => kindsOfTokens.findIndex(k => k.id === id)).filter(i => i >= 0 && levelOf(kindsOfTokens[i]) === level).map(i => tokenRow(i, level)))
    }
    return [el('div', {className: 'switches'}, ...top), list]
  })
}

function tokenRow(i, level) {
  const k = kindsOfTokens[i], icon = el('i', {}), n = state.tokens?.[k.id] || 0
  icon.style.backgroundPositionX = `${-26 * i}px`
  const [name, more] = k.name.split(': ')
  const text = el('span', {title: more || ''}, el('b', {textContent: name}))
  if (more) text.append(el('small', {textContent: more}))
  const grip = ico('grip')
  grip.classList.add('grip')
  const row = el('div', {className: 'kind', tabIndex: online ? 0 : -1}, grip, el('em', {}), icon, text, el('small', {textContent: n ? `Собрано ${n}` : ''}))
  const up = button('toktop' + k.id, '', () => {
    row.parentNode.querySelector('h2').after(row)
    keepOrder(row.parentNode)
  }, !online, '', 'top')
  up.title = 'В самый верх'
  up.setAttribute('aria-label', `${name}: в самый верх`)
  row.append(up)
  row.dataset.id = k.id
  row.dataset.key = 'tok' + k.id
  row.dataset.level = level
  row.setAttribute('aria-label', `${name}. Стрелки вверх и вниз двигают токен`)
  row.onpointerdown = e => { if (e.button === 0 && online && !e.target.closest('button')) grab(row, e) }
  row.onkeydown = e => {
    if (e.target !== row || e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return
    e.preventDefault()
    const next = e.key === 'ArrowUp' ? row.previousElementSibling : row.nextElementSibling
    if (!next || next === row.parentNode.firstElementChild) return
    e.key === 'ArrowUp' ? next.before(row) : next.after(row)
    keepOrder(row.parentNode)
    document.querySelector(`[data-key="tok${k.id}"]`)?.scrollIntoView({block: 'nearest'})
  }
  return row
}

// keepOrder записывает то, что сейчас в списке: место строки это важность, а заголовок над ней говорит, собирать ли.
function keepOrder(list) {
  const order = [], levels = {}
  let part = 2
  for (const e of list.children) {
    if (e.dataset.part) part = +e.dataset.part
    else { order.push(e.dataset.id); levels[e.dataset.id] = part }
  }
  save({tokenOrder: order, tokenLevel: levels})
}

// grab тащит строку за мышкой, остальные расступаются. У края страницы список сам едет дальше.
function grab(row, start) {
  const list = row.parentNode, page = $('page'), before = [...list.children]
  const inRow = start.clientY - row.getBoundingClientRect().top
  let y = start.clientY, moved = false, frame = 0, last = 0
  const calm = matchMedia('(prefers-reduced-motion:reduce)').matches
  const slide = change => { // показывает, как соседи уезжают на новое место
    const near = [row.previousElementSibling, row.nextElementSibling].filter(Boolean)
    const was = near.map(e => e.offsetTop)
    change()
    if (!calm) near.forEach((e, i) => { if (e.offsetTop !== was[i]) e.animate([{transform: `translateY(${was[i] - e.offsetTop}px)`}, {transform: 'none'}], {duration: 120, easing: 'ease-out'}) })
  }
  const place = () => {
    const base = list.getBoundingClientRect().top - list.offsetTop
    for (let i = 0; i < 60; i++) {
      const mid = y - inRow + row.offsetHeight / 2 - base, up = row.previousElementSibling, down = row.nextElementSibling
      if (up && up !== list.firstElementChild && mid < up.offsetTop + up.offsetHeight / 2) slide(() => up.before(row))
      else if (down && mid > down.offsetTop + down.offsetHeight / 2) slide(() => down.after(row))
      else break
      let e = row
      while (!e.dataset.part) e = e.previousElementSibling
      row.dataset.level = e.dataset.part
    }
    row.style.transform = `translateY(${y - inRow - base - row.offsetTop}px)`
  }
  const run = now => {
    const r = page.getBoundingClientRect(), edge = 56, step = Math.min(40, now - (last || now))
    last = now
    const pull = y < r.top + edge ? (y - r.top - edge) / edge : y > r.bottom - edge ? (y - r.bottom + edge) / edge : 0
    if (pull) page.scrollTop += Math.max(-1.5, Math.min(1.5, pull)) * step
    place()
    frame = requestAnimationFrame(run)
  }
  const move = e => {
    y = e.clientY
    if (!moved && Math.abs(y - start.clientY) > 3) {
      moved = true
      held = row
      row.classList.add('held')
      document.body.classList.add('dragging')
      row.setPointerCapture(start.pointerId)
      frame = requestAnimationFrame(run)
    }
  }
  const end = keep => {
    cancelAnimationFrame(frame)
    removeEventListener('pointermove', move); removeEventListener('pointerup', drop); removeEventListener('pointercancel', cancel); removeEventListener('keydown', key, true)
    document.body.classList.remove('dragging')
    row.classList.remove('held')
    row.style.transform = ''
    held = null
    if (!moved) return
    if (keep) return keepOrder(list)
    list.replaceChildren(...before)
    was.tokens = ''
    draw()
  }
  const drop = () => { if (moved) place(); end(true) }
  const cancel = () => end(false)
  const key = e => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); end(false) } }
  addEventListener('pointermove', move); addEventListener('pointerup', drop); addEventListener('pointercancel', cancel); addEventListener('keydown', key, true)
}
