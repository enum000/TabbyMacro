// Вход и каталог путей: данные и действия, без вида. Окно слушает событие «beta» и рисует то, что лежит в window.beta.
// app.js передаёт сюда каждое состояние из /api/live: beta.hear(s).
{
  const codes = {norole: 'no-role', nomember: 'no-server', offline: 'offline', version: 'old', discord: 'offline', '': 'offline'}
  const names = {test: 'На проверке', owner: 'Ждёт решения Floz', fix: 'Не работает', ready: 'Готов', refuse: 'Не принят', old: 'Устарел'}
  const roleNames = r => [r.owner && 'Создатель', r.tester && 'Tester', r.mapper && 'Paths Recorder', !r.owner && !r.tester && !r.mapper && 'Участник сервера'].filter(Boolean)
  let seen = -1, was = ''

  const beta = window.beta = {
    login: 'check',  // check, need, wait, ok, no-server, no-role, offline, old
    text: '',        // почему не пустили, словами сервера
    off: false,      // работаем без связи с сервером, каталог может быть старым
    me: null,        // {id, name, avatar, roles: ['Tester'], tester, recorder, owner}
    paths: [],       // см. pathOf
    rating: [],      // {id, name, ready, all, stars, good}: принято, всего, средняя оценка, доля удачных проходов или -1
    news: [],        // последние новости строками, свежая в конце
    trial: null,     // {path, n, field, tries, passed, going, error}: чужой путь, который сейчас проверяют
    names,
    hear, load,
    signIn: () => ask('login'), cancel: () => ask('login/cancel'), again: () => ask('login/again'), signOut: () => ask('logout'), join: () => ask('login/join'),
    take: v => ask('catalog/take', v), try: v => ask('catalog/try', v),
    offer: (field, text) => ask('catalog/offer', {field, text}),
    offerHive: hive => ask('catalog/offer', {hive}),
    review: (v, works, stars, text) => ask('catalog/review', {...v, works, stars, text}),
    decide: (v, status, text) => ask('catalog/decide', {...v, status, text}), // ready, refuse, old, test
  }
  const tell = () => dispatchEvent(new Event('beta'))

  // Все действия возвращают текст ошибки или пустую строку. v — версия пути из paths[].versions.
  async function ask(what, v = {}) {
    try {
      const {path, n, field, hive, text, works, stars, status} = v
      const r = await fetch('/api/' + what, {method: 'POST', body: JSON.stringify({path, n, field, hive, text, works, stars, status})})
      return (await r.json()).error || ''
    } catch { return 'нет связи с программой' }
  }

  function hear(s) {
    const a = s.access
    if (!a) return
    beta.login = {ok: 'ok', check: 'check', login: 'need', wait: 'wait'}[a.status] || codes[a.code] || 'offline'
    beta.text = a.text; beta.off = a.off
    const r = a.me.rank
    beta.me = a.status === 'ok' ? {id: a.me.id, name: a.me.name, avatar: a.me.avatar, roles: roleNames(r), tester: r.tester, recorder: r.mapper, owner: r.owner} : null
    beta.news = s.news || []
    beta.trial = s.trial?.path ? s.trial : null
    if (a.status !== 'ok') { beta.paths = []; beta.rating = []; seen = -1 }
    const is = JSON.stringify([beta.login, beta.text, beta.off, beta.me, beta.news, beta.trial])
    if (a.status === 'ok' && (s.catalog !== seen || s.rev !== hear.rev)) { seen = s.catalog; hear.rev = s.rev; load() }
    if (is !== was) { was = is; tell() }
  }

  async function load() {
    try {
      const r = await fetch('/api/catalog')
      const v = r.ok ? await r.json() : null
      if (!v?.catalog || beta.login !== 'ok') return
      beta.paths = v.catalog.paths.filter(p => !p.hive).map(p => pathOf(p, v.mine))
      beta.rating = v.catalog.rating
      beta.enough = v.catalog.enough
      tell()
    } catch { /* следующая перемена придёт сама */ }
  }

  // pathOf добавляет к пути то, что нужно окну: проценты, токены в минуту и что человеку можно с ним сделать.
  function pathOf(p, mine) {
    const versions = p.versions.map((v, i) => {
      const r = v.runs, open = ['test', 'owner', 'fix'].includes(v.status), me = beta.me || {}
      return {
        path: p.id, n: v.n, status: v.status, name: names[v.status], note: v.note, answer: v.answer, made: v.made, sec: v.sec, walls: v.walls,
        good: v.good, bad: v.bad, stars: v.stars, reviews: v.reviews, checked: v.mine,
        runs: r.all, success: r.all ? r.ok / r.all : -1, perMin: r.sec ? r.tokens / r.sec * 60 : -1, honeyHour: r.sec ? r.honey / r.sec * 3600 : -1, stuck: r.stuck || {}, snags: r.snags || 0,
        installed: mine[p.field] === `${p.id}-${v.n}`,
        can: {take: v.status === 'ready', try: open && (me.tester || me.owner), review: open && (me.tester || me.owner) && !p.own, decide: !!me.owner && i === p.versions.findIndex(q => q.status === v.status)},
      }
    })
    const ready = versions.find(v => v.status === 'ready')
    return {id: p.id, field: p.field, by: p.name, own: p.own, versions, latest: versions[0], ready, installed: versions.some(v => v.installed)}
  }
}
