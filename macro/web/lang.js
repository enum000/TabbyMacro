// Язык меню. Страница внутри русская, а перед показом каждая надпись переводится по словарю en.json: words и lang приходят из
// words.js. Правила те же, что у острова в lang.go. Скрипт стоит в самом начале страницы, поэтому русский текст не мелькает.
document.documentElement.lang = lang
const forms = Object.entries(words).filter(([k]) => k.includes('%s')).map(([k, to]) => ({parts: k.split('%s'), to, size: k.replaceAll('%s', '').length, loose: ['и', 'до'].includes(k.replaceAll('%s', '').trim())})).sort((a, b) => b.size - a.size)
const known = new Map()
const rus = /[Ѐ-ӿ«]/, comma = /^\d+,\d+$/

function tr(s) {
  if (lang === 'ru' || !rus.test(s) && !comma.test(s)) return s
  let t = known.get(s)
  if (t === undefined) {
    if (known.size > 4000) known.clear()
    known.set(s, t = trSay(s))
  }
  return t
}

function trSay(s) {
  if (comma.test(s)) return s.replace(',', '.')
  if (!rus.test(s)) return s
  const text = s.trim(), at = s.indexOf(text)
  return s.slice(0, at) + trPhrase(text.replace(/\s*\n\s*/g, ' ')) + s.slice(at + text.length)
}

function trPhrase(s) {
  const small = s[0].toLowerCase() + s.slice(1), up = t => t && t.charAt(0).toUpperCase() + t.slice(1)
  const whole = Object.hasOwn(words, s) ? words[s] : Object.hasOwn(words, small) ? up(words[small]) : trFit(s, small)
  if (whole !== undefined) return whole
  for (const sep of [' · ', '. ', '; ', ': ', ', ', ' ×']) if (s.includes(sep)) return s.split(sep).map(trSay).join(sep)
  return trFit(s, small, true) ?? s
}

// loose — «это и то» подходит почти ко всему, поэтому только в последнюю очередь.
function trFit(s, small, loose = false) {
  for (const f of forms) {
    if (f.loose !== loose) continue
    const same = trMatch(f, s), got = same || trMatch(f, small)
    if (!got) continue
    const t = f.to.split('%s').map((p, i) => i ? trSay(got[i - 1] ?? '') + p : p).join('')
    return same ? t : t.charAt(0).toUpperCase() + t.slice(1)
  }
}

function trMatch({parts, size}, s) {
  const last = parts.length - 1
  if (s.length < size || !s.startsWith(parts[0]) || !s.endsWith(parts[last])) return
  s = s.slice(parts[0].length, s.length - parts[last].length)
  const got = []
  for (const p of parts.slice(1, last)) {
    const i = s.indexOf(p)
    if (i < 0) return
    got.push(s.slice(0, i))
    s = s.slice(i + p.length)
  }
  return [...got, s]
}

if (lang !== 'ru') {
  const attrs = ['title', 'aria-label', 'placeholder', 'alt']
  const node = n => {
    if (n.nodeType === 3) { const t = tr(n.data); if (t !== n.data) n.data = t; return }
    if (n.nodeType !== 1 || n.tagName === 'SCRIPT' || n.tagName === 'STYLE') return
    for (const a of attrs) if (n.hasAttribute(a)) { const v = n.getAttribute(a), t = tr(v); if (t !== v) n.setAttribute(a, t) }
    for (const k of n.childNodes) node(k)
  }
  new MutationObserver(list => {
    for (const m of list) {
      if (m.type === 'childList') m.addedNodes.forEach(node)
      else if (m.type === 'characterData') node(m.target)
      else { const v = m.target.getAttribute(m.attributeName), t = v && tr(v); if (t !== v) m.target.setAttribute(m.attributeName, t) }
    }
  }).observe(document, {childList: true, characterData: true, subtree: true, attributes: true, attributeFilter: attrs})
}
