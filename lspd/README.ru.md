# lspd: демон языковых серверов

[English](README.md) | **Русский**

> Перевод. Основная версия — английская; при расхождении верна она.

Демон языковых серверов (LSP) для мода `code`. Один демон на пользователя держит серверы всех
проектов. Мод говорит с ним по WebSocket JSON. Протокол — в [PROTOCOL.md](PROTOCOL.ru.md).

## Что делает

- Запускает сервер на пару (сервер, корень проекта), делает `initialize` и `initialized`.
- Ведёт открытые файлы: один на демон, счётчик ссылок по клиентам, версии считает сам, текст целиком.
- Передаёт запросы серверу и приводит ответы к форме протокола: пути вместо URI, `Location`,
  `Symbol` с `children`, правки rename, hover в markdown.
- Новый запрос того же метода к тому же файлу отменяет прежний. Таймаут — 15 с.
- Форматирование и code actions: `codeActions` даёт список, `applyCodeAction` — правки действия.
  Команды действий демон выполняет сам и собирает `workspace/applyEdit` сервера в ответ.
- Рассылает диагностики всем клиентам; новый клиент сразу получает текущие. Серверам, которые
  отдают диагностики только по запросу (TypeScript 7), демон сам шлёт `textDocument/diagnostic`
  после открытия и правки файла.
- Падение сервера: перезапуск через 1, 2, 4… до 30 с, файлы открываются заново. Пять падений
  за 3 минуты — `failed`. Сервер без файлов 15 минут — остановка.
- Демон без клиентов 10 минут — выход.

## Раскладка

```
lspd/
  src/cli.mjs        ensure | stop | status | serve (serve запускает ensure)
  src/control.mjs    CLI: поиск, запуск, остановка демона
  src/statefile.mjs  файл состояния (атомарная запись, 0600) и lock-файл ensure
  src/daemon.mjs     HTTP + WebSocket на 127.0.0.1, клиенты, рассылка
  src/session.mjs    сообщения одного клиента, отмена, таймауты
  src/documents.mjs  открытые файлы, счётчики, версии
  src/server.mjs     процесс сервера: старт, перезапуск, простой
  src/pull.mjs       pull-диагностики
  src/registry.mjs   таблица серверов, корень проекта, команды
  src/normalize.mjs  ответы LSP → формы протокола
  test/              тесты (node --test), fixtures/fake-server.mjs — поддельный сервер
```

`packages/<имя>/` — npm-пакеты серверов (`package.json` и `package-lock.json`), `packages.json` —
какие пакеты есть в релизе: для платформы ли он, какие файлы вынести наверх (нативный `tsc` TypeScript 7),
Go-программы (`gopls`), программы, скачанные как есть (`merman` — рендерер диаграмм мода code: `standalone`, он
работает вне демона и не требует Node). Их собирает `tools/dist.mjs`.

После установки релиза:

```
…/herdr-tools/current/lspd/       src/, node_modules/ (только ws и vscode-jsonrpc/protocol)
…/herdr-tools/lsp/node-<версия>/  Node, на котором работают демон и npm-серверы
…/herdr-tools/lsp/<пакет>-<версия>/  серверы, по одному на пакет, по требованию
…/herdr-tools/lsp/merman-<версия>/  рендерер диаграмм (herdr-tools diagram), по требованию
```

`herdr-tools lsp ensure` запускает `cli.mjs` на Node из пакета и передаёт `HERDR_TOOLS_LSP_DIR`.
PATH пользователя не нужен: npm-серверы запускает тот же node, что и демон, нативные — по пути в пакете.
Сервер, чей пакет не установлен, получает состояние `missing` с полем `package`; мод предлагает его
поставить (`herdr-tools lsp install <пакет>`) и шлёт `rescan`.

## Команды

- `herdr-tools lsp ensure` — печатает `{"port", "token"}`; запускает демон, если он не запущен.
  Два одновременных вызова запускают один демон (lock-файл). Без Node — код 3.
- `herdr-tools lsp status` — состояние демона и серверов JSON.
- `herdr-tools lsp stop` — останавливает демон и его серверы. Установка релиза делает это сама.

CLI говорит с демоном по HTTP на том же порту, с тем же токеном: `GET /health`, `GET /status`,
`POST /shutdown`. `GET /id` не требует токена и отвечает `{id}` — первые 16 hex-знаков SHA-256 токена:
по нему `herdr-tools lsp remote` узнаёт, какое ssh-соединение ведёт к демону, не отправляя токен.

Make: `make lint`, `make test` (`npm ci` при необходимости; тест с настоящим TS 7 берёт его из devDependencies).

## Новый сервер

1. npm-сервер — папка `packages/<имя>/` с `package.json` (точная версия) и `package-lock.json`
   (`npm install --package-lock-only`); не из npm — запись в `packages.json` (`go`, `files`, `platform`).
2. Строка в `SERVERS` в `src/registry.mjs`: `name`, `languages` (languageId), `command`
   (`{package, npm: '<bin>'}` или `{package, file: '<путь в пакете>'}`), `args`, `root`
   (`{kind: 'nearest', markers: [...]}` или `{kind: 'go'}`).
3. Таблицу в `PROTOCOL.md` и тест в `test/registry.test.mjs`.

`HERDR_CODE_LSP_SERVERS` (JSON-массив строк таблицы) заменяет таблицу. Только для тестов.

## Состояние и логи

- `$XDG_STATE_HOME/herdr-tools/lspd-<версия>.json` (по умолчанию `~/.local/state/herdr-tools/`) — `{port, token, pid}`: herdr-tools называет файлы по релизу (`HERDR_TOOLS_LSPD_NAME`), поэтому у каждого релиза свой демон; без переменной — `lspd.json`.
- `lspd-<версия>.log` там же: демон и stderr серверов. Больше 5 МБ — уходит в `….log.1`.
