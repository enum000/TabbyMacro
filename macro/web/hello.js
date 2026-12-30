// Приветствие. В первый раз «hello» пишется не спеша, потом «Добро пожаловать» и выбор языка. Дальше при каждом запуске только
// быстрое «hello», щелчок или клавиша его пропускает. Макрос и клавиши F1–F4 от него не зависят, а вход тем временем проверяется.
// Конец отмеряют часы, а не анимация: если окно её не нарисует, меню всё равно откроется.
{
  const id = name => document.getElementById(name), box = id('hello'), line = box.querySelector('path'), ask = id('helloAsk')
  const quick = greeted, back = sessionStorage.getItem('hello') // страница открылась заново уже на выбранном языке
  const still = (localStorage.getItem('move') || (matchMedia('(prefers-reduced-motion:reduce)').matches ? 'off' : 'on')) === 'off'
  const soft = 'cubic-bezier(.16,1,.3,1)', write = quick ? 850 : 2100
  let step = 'wait', timer
  sessionStorage.removeItem('hello')

  const next = (f, ms) => { clearTimeout(timer); timer = setTimeout(f, ms) }

  function begin() {
    if (step !== 'wait' || document.hidden) return
    step = 'write'
    if (still) box.animate([{opacity: 0}, {opacity: 1}], 200)
    else {
      line.animate([{strokeDashoffset: 1, opacity: 0}, {opacity: 1, offset: .02}, {strokeDashoffset: 0, opacity: 1}], {duration: write, easing: 'cubic-bezier(.5,.1,.3,1)'})
    }
    box.classList.add('on')
    next(quick ? leave : choose, still ? 600 : write + (quick ? 180 : 350))
  }

  function choose() {
    if (step === 'choose') return
    step = 'choose'
    line.getAnimations().forEach(a => a.finish())
    const word = id('helloWord'), from = word.getBoundingClientRect()
    ask.hidden = false
    const to = word.getBoundingClientRect()
    if (!still) {
      word.animate([{transform: `translateY(${from.top + from.height / 2 - to.top - to.height / 2}px) scale(${from.width / to.width})`}, {transform: 'none'}], {duration: 800, easing: soft})
      ;[...ask.querySelectorAll('h1,p,button')].forEach((e, i) => e.animate([{opacity: 0, transform: 'translateY(18px)'}, {opacity: 1, transform: 'none'}], {duration: 600, easing: soft, delay: 180 + i * 80, fill: 'backwards'}))
    }
    ask.querySelector('.now').focus({focusVisible: false})
  }

  async function pick(to) {
    if (step !== 'choose') return
    step = 'pick'
    const v = await post('lang', {lang: to})
    if (v.error) toast(upper(v.error), true) // язык не сохранился, но в меню пустить надо
    else if (to !== lang) {
      sessionStorage.setItem('hello', 'done')
      await box.animate([{opacity: 1}, {opacity: 0}], {duration: still ? 1 : 220, fill: 'forwards'}).finished
      location.reload()
      return
    }
    leave()
  }

  function leave() {
    if (step === 'gone') return
    step = 'gone'
    clearTimeout(timer)
    document.documentElement.classList.remove('greeting')
    box.classList.add('off')
    box.animate([{opacity: 1}, {opacity: 0}], {duration: 320, easing: 'ease-out', fill: 'forwards'})
    setTimeout(() => { box.hidden = true }, 320)
    try { arrive() } catch { /* меню покажется и без выезда */ }
  }

  if (!back) {
    for (const [to, name] of [['ru', 'Русский'], ['en', 'English']]) {
      const b = document.createElement('button')
      b.type = 'button'
      b.lang = to
      b.className = to === lang ? 'now' : ''
      b.innerHTML = `<svg class="flag" aria-hidden="true"><use href="#i-${to}"/></svg>`
      b.append(name)
      b.onclick = () => pick(to)
      id('helloLang').append(b)
    }
    document.documentElement.classList.add('greeting')
    box.hidden = false
    box.addEventListener('pointerdown', () => { if (step === 'write') quick ? leave() : choose() })
    addEventListener('keydown', e => {
      if (step === 'gone' || /^F\d+$/.test(e.key)) return
      if (step === 'write' && !e.repeat) { e.preventDefault(); quick ? leave() : choose() }
      else if (step === 'choose' && ['ArrowLeft', 'ArrowRight'].includes(e.key)) {
        const all = [...id('helloLang').children]
        all[all.indexOf(document.activeElement) === 0 ? 1 : 0].focus()
      }
    })
    if (window.chrome?.webview) {
      addEventListener('shown', begin) // окно вышло на экран
      setTimeout(begin, 1500)
    } else begin()
    document.addEventListener('visibilitychange', begin)
  }
}
