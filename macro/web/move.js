// Движение в окне, как у островка: быстро начинается и мягко останавливается, а новое проявляется на своём месте.
// Двигаются только transform и opacity, это работа видеокарты. Пока человек не в этом окне (играет или макрос фармит), не движется ничего.
const calmly = matchMedia('(prefers-reduced-motion:reduce)')
const move = {
  on: false,
  // Выбор человека важнее настройки Windows: на многих компьютерах анимации в ней выключены ради скорости.
  get want() { const v = localStorage.getItem('move'); return v ? v === 'on' : !calmly.matches },
  set want(v) { localStorage.setItem('move', v ? 'on' : 'off'); move.check() },
  check() { move.on = move.want && document.hasFocus() && !document.hidden; document.documentElement.classList.toggle('move', move.on) },
}
for (const e of ['focus', 'blur', 'pageshow']) addEventListener(e, move.check)
document.addEventListener('visibilitychange', move.check)
calmly.onchange = move.check
move.check()

const soft = 'cubic-bezier(.16,1,.3,1)'
const play = (e, frames, ms = 340, more) => move.on ? e.animate(frames, {duration: ms, easing: soft, fill: 'backwards', ...more}) : null
const seenOn = r => r.width > 0 && r.bottom > 0 && r.top < innerHeight

// movers — то, что умеет ездить: поля, строки, открытые панели. По имени узнаём ту же строку после перерисовки.
const nameOf = e => e.dataset.mv || e.dataset.key
const movers = () => $('page').querySelectorAll('[data-mv],.kind')
// groups — ряды кнопок, из которых нажата одна. Имя ряда: его первая кнопка и поле, в котором он стоит.
function* groups(box) {
  for (const g of [...box.matches('.seg,.chips') ? [box] : [], ...box.querySelectorAll('.choice>div,.seg,.chips')]) {
    const on = g.querySelector('[aria-pressed=true]')
    if (on) yield [g.firstElementChild.dataset.key + (g.closest('[data-mv]')?.dataset.mv || ''), on]
  }
}

// glide — жёлтая плашка переезжает и меняет ширину. Она лежит под текстом, поэтому буквы не растягиваются.
function glide(e, old) {
  const now = e.getBoundingClientRect()
  if (!now.width || !old.width || Math.abs(now.top - old.top) > 40 || Math.abs(now.left - old.left) + Math.abs(now.width - old.width) < 1) return
  play(e, [{transformOrigin: '0 50%', transform: `translate(${old.left - now.left}px,${old.top - now.top}px) scaleX(${old.width / now.width})`}, {transformOrigin: '0 50%', transform: 'none'}], 380, {pseudoElement: '::before'})
}

// moving запоминает, где всё стояло, меняет страницу и плавно ведёт к новому месту.
function moving(box, change) {
  if (!move.on || !box.getClientRects().length) return change()
  const was = new Map([...movers()].map(e => [nameOf(e), e.getBoundingClientRect()]))
  const picked = new Map([...groups(box)].map(([k, e]) => [k, [e.dataset.key, e.getBoundingClientRect()]]))
  const main = box.id === 'go' && box.querySelector('.main')?.getBoundingClientRect()
  change()
  const all = [...movers()].map(e => [e, was.get(nameOf(e)), e.getBoundingClientRect()])
  let n = 0
  if (!move.whole) for (const [e, old, now] of all) {
    if (!seenOn(now) && !(old && seenOn(old))) continue
    if (!old) { if (was.size) play(e, [{opacity: 0, transform: 'translateY(-10px) scale(.985)'}, {opacity: 1, transform: 'none'}], 320, {delay: Math.min(n++, 8) * 25}) }
    else if (Math.abs(old.top - now.top) > .5) play(e, [{transform: `translateY(${old.top - now.top}px)`}, {transform: 'none'}])
  }
  for (const [k, e] of groups(box)) { const old = picked.get(k); if (old && old[0] !== e.dataset.key) glide(e, old[1]) }
  if (!main) return
  for (const b of box.children) b.classList.contains('main') ? glide(b, main) : play(b, [{opacity: 0, transform: 'translateX(-24px)'}, {opacity: 1, transform: 'none'}], 380)
}

// enter — раздел выезжает с той стороны, где его вкладка, части идут друг за другом.
function enter(tab, side) {
  if (!move.on) return
  let n = 0
  for (const e of tab.querySelectorAll('.bed,.add,.picker,#sum,.empty,.bar2,.switches,.kind,.kinds h2,tr,.stages li,#stats,#lines,section')) {
    if (n > 11) break
    if (!seenOn(e.getBoundingClientRect()) || e.parentNode.closest('.picker,tr,section')) continue
    play(e, [{opacity: 0, transform: side ? `translateX(${side * 28}px)` : 'translateY(16px)'}, {opacity: 1, transform: 'none'}], 380, {delay: n++ * 22})
  }
}

// atOnce меняет страницу разом, без езды отдельных частей, а потом показывает её целиком. Жёлтая плашка при этом едет.
function atOnce(change, then) {
  move.whole = true
  try { change() } finally { move.whole = false }
  then()
}

const rise = (e, y = 14) => play(e, [{opacity: 0, transform: `translateY(${y}px)`}, {opacity: 1, transform: 'none'}])

// count — число бежит от старого к новому.
const counts = {}
function count(e, key, to, show) {
  const from = counts[key]
  counts[key] = to
  if (!move.on || from === undefined || from === to) return
  const start = performance.now()
  const step = now => {
    if (!e.isConnected || !move.on) return void (e.isConnected && show(to))
    const t = Math.min(1, (now - start) / 600)
    show(from + (to - from) * (1 - (1 - t) ** 4))
    if (t < 1) requestAnimationFrame(step)
  }
  show(from)
  requestAnimationFrame(step)
}
