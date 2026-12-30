// Шапка окна. Она нужна, только когда меню открыто в своём окне (menu_windows.go), а не в браузере.
{
  const host = window.chrome?.webview, bar = document.getElementById('frame'), root = document.documentElement
  if (host) {
    const say = what => host.postMessage(what)
    root.dataset.frame = 'app'
    bar.hidden = false
    host.addEventListener('message', e => {
      if (e.data === 'shown') { // окно на экране: ответить, когда кадр правда нарисован
        dispatchEvent(new Event('shown'))
        requestAnimationFrame(() => requestAnimationFrame(() => say('painted')))
        return
      }
      root.dataset.frame = e.data
      const close = document.getElementById('fClose'), name = e.data.endsWith('game') ? 'Спрятать окно, остров останется в игре' : 'Закрыть программу'
      close.title = name
      close.setAttribute('aria-label', name)
    })
    for (const [id, what] of [['fMin', 'min'], ['fMax', 'max'], ['fClose', 'close']]) document.getElementById(id).onclick = () => say(what)
    bar.addEventListener('pointerdown', e => { if (e.button === 0 && !e.target.closest('button')) say(e.detail > 1 ? 'max' : 'drag') })
    addEventListener('keydown', e => {
      // клавиши браузера в программе лишние
      if (e.key === 'F5' || e.key === 'F7' || e.ctrlKey && ['r', 'p', 'f', 'g', 'j', 'u', 's', '+', '-', '='].includes(e.key.toLowerCase())) e.preventDefault()
    })
    addEventListener('dragstart', e => e.preventDefault())
    say('ready')
  }
}
