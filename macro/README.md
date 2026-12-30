# Код Tabby Macro

Вся программа собрана в одном пакете Go. Файлы одной темы начинаются одинаково, а файлы на `_test.go` содержат проверки.

## Папки

| Папка | Что внутри |
|---|---|
| [`web`](web) | Меню программы |
| [`natro`](natro) | Дороги и рисунки ходьбы из Natro Macro |
| [`pictures`](pictures) | Образцы, по которым макрос узнаёт значки на экране |
| [`icons`](icons), [`appicon`](appicon), [`font`](font) | Значки и шрифты программы |
| [`testdata`](testdata) | Снимки и записи для проверок |

## Файлы по темам

| Тема | Файлы |
|---|---|
| Запуск, настройки и круг фарма | `main.go`, `config.go`, `engine.go`, `errand.go`, `pause.go`, `soon.go` |
| Дороги и движение | `natro*.go`, `walk.go`, `flight.go`, `flown.go`, `land.go`, `reach.go`, `slide.go`, `straight.go`, `patterns.go` |
| Поиск своего места и возвращение на дорогу | `stuck.go`, `astray.go`, `recall.go`, `rescue.go`, `reborn.go`, `place.go`, `plate.go`, `sprinkler.go`, `check.go` |
| Токены и нейросеть | `tokens*.go`, `smart.go` |
| Мёд, рюкзак и шар | `honey.go`, `balloon.go`, `income.go`, `number.go`, `vision.go` |
| Плантеры | `planter*.go` |
| Сбор наград | `collect*.go` |
| Квесты | `quest*.go` |
| Супер-чек | `super.go`, `web/check.js` |
| Скорость персонажа | `speed.go`, `haste.go` |
| Окна поверх игры | `look.go`, `ahead.go`, `island*.go`, `eyes*.go`, `trail*.go` |
| Язык программы | `lang*.go`, `web/lang.js`, словарь `web/en.json` |
| Окно меню и значок в трее | `menu_windows.go`, `webview_windows.go`, `tray*.go` |
| Работа с окном игры | `game*.go`, `fit.go`, `screen.go`, `popup.go`, `sign.go` |
| Статус в профиле Discord | `presence*.go` |
| Автообновление | `update.go`, `datadir.go` (где лежат данные) |
| Вход и связь с сервером | `access.go`, `beta.go`, `hub.go`, `usage.go`, `catalog.go`, `kit*.go`, `secret*.go` |

## Новые надписи

Надписи в коде пишутся по-русски, а английский перевод дописывается в `web/en.json`. Вместо подставляемых слов и чисел там стоит `%s`. Проверка `TestEnglish` назовёт каждую надпись без перевода.

## Проверки

Из корня проекта:

```sh
go test -tags kit ./macro
```

Проверки, которым нужен файл нейросети, без него пропускаются.
