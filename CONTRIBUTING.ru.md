# Как участвовать в herdr-tools

[English](CONTRIBUTING.md) | **Русский**

> Перевод. Основная версия — английская; при расхождении верна она.

Как репозиторий собирается, тестируется и выпускается. Что делает herdr-tools — в [README](README.ru.md);
почему он так устроен — в [docs/concepts.ru.md](docs/concepts.ru.md).

## Что нужно

Go, Node ≥ 22, npm и make. Для `make herdr` ещё нужен rsync, для `make check-linux` — docker, для `make publish` —
`gh`, вошедший в GitHub. `make lint` проверяет типы модов по API установленного Herdr, поэтому Herdr должен быть установлен.

## Устройство репозитория

```
layouts/herdr-ws.json   layout «Herdr + ws»: собирает моды ниже в одно окно
keys.json               клавиши редактора: агент объединяет их с keys.json Herdr
RECIPE.md, preview.png  запись галереи Herdr: описание для агента и снимок окна
LICENSE                 MIT
mods/
  code/                 редактор: файлы, вкладки, поиск, LSP          docs/code.ru.md
  ws-git/               проекты ws (моно- и мультирепо), панель Repos  docs/ws-git.ru.md
  sheet-side-ws/        форк встроенного sheet-side: пространства по проектам ws   docs/sidebar.ru.md
  herdr-agents/         Agents settings, лимиты, активность           docs/agents.ru.md
  sheet-tabs-ws/        клон встроенного sheet-tabs                   docs/agents.ru.md#клоны-встроенных-модов
  new-menu-ws/          форк встроенного new-menu (меню «+»)          docs/agents.ru.md#клоны-встроенных-модов
shared/                 модули нескольких модов; копии в mods/ пишет tools/sync-shared.mjs
  contracts.js          имена модов, блоков layout и shared-ключей, на которые моды опираются друг у друга
  tools.js, env.js      где лежат CLI релиза и как их запускать здесь и на других машинах, проверка API
  release.js            релиз, который моды ставят: версия, адрес на GitHub, SHA-256 его SHA256SUMS (пишет make release)
  bootstrap.js          скрипт установки релиза: моды запускают его, make install — тоже
upstream/               снимки встроенных модов, от которых отошли форки
ws/                     Go: CLI ws, herdr-agents, herdr-tools (установщик), herdr-git (bin/git на macOS)   ws/README.ru.md
lspd/                   демон языковых серверов и его пакеты (packages/)     lspd/README.ru.md
tools/                  dist.mjs (сборка), release.mjs (закрепление и публикация), bootstrap.mjs (установка dist/),
                        vendor.mjs (клоны), sync-shared.mjs, deps.json (rg, Node, git для macOS с SHA-256)
```

Общий модуль правят в `shared/`, затем `make sync-shared`. Копия в `mods/` начинается строкой
`// Generated from shared/…`, и `make lint` падает, если она разошлась с источником.

## Сборка и тесты

```sh
make lint            # копии shared/, node --check, tsc по API установленного Herdr, sh -n скрипта установки, gofmt и go vet
make test            # node --test, go test -race, тесты lspd
make install         # релиз для этого компьютера в dist/ и его установка тем же скриптом, что у модов
make herdr           # моды и layout этой копии в домашнюю папку Herdr, поверх прежних (разработка)
make check           # lint, test, install, herdr, check-upstream, herdr-app check каждого мода, herdr-tools doctor
make dist            # релизы для darwin и linux, arm64 и amd64
make check-linux     # релизы Linux в контейнерах docker: удалённая установка, CLI, Node, языковые серверы
make check-upstream  # код 1, если Herdr поменял встроенные моды, от которых сделаны клоны
make sync-upstream   # после обновления Herdr: клоны заново, форки — трёхсторонним слиянием
```

Запускайте `make lint` до `make test`. Исправление или изменение поведения приходит с тестом, который его показывает.

С чего начать:

- Команды `ws`: `ws/cmd/ws`, `ws/internal/*`; см. [ws/README.ru.md](ws/README.ru.md#разработка).
- Логика модов без импорта `herdr` лежит в обычных модулях, рядом с ними тесты `node --test`
  (например, `mods/sheet-side-ws/group.js`, `shared/catalog.js`).
- Новый языковой сервер: [lspd/README.ru.md](lspd/README.ru.md#новый-сервер).
- После обновления Herdr: [docs/agents.ru.md](docs/agents.ru.md#клоны-встроенных-модов).

## API между модами и CLI

`API` в `ws/internal/version` и в `shared/tools.js`: поднимайте обе вместе при любом изменении команд или JSON,
которое старый мод прочитал бы неверно. Мод, который находит CLI с другим API, ставит релиз, который называет сам.

## Документация

- Основные — английские страницы. У каждой рядом русский перевод, `<name>.ru.md`, с переключателем языка
  вверху. Меняйте обе в одном изменении; если перевести не можете, скажите об этом в изменении.
- Используйте термины [глоссария](docs/glossary.md).
- В `CHANGELOG.md` под `## [Unreleased]` добавляется строка на каждое изменение, которое заметят люди.

## Выпуск релиза

### Какую часть версии поднимать

Версии следуют [Semantic Versioning](https://semver.org/lang/ru/). До 1.0 старшая версия остаётся 0, а две
другие части берут её роли:

- **Минорная** (`0.Y.0`): что-то перестаёт работать как раньше, для людей или между модами и CLI: поднят
  `API` (см. выше), ключ настроек, поле `.ws.json` или формат файла переименован или удалён и старый больше не
  читается, функция удалена или ведёт себя иначе, нужен более новый Herdr.
- **Патч** (`0.y.Z`): всё, что остаётся совместимым: новые функции, исправления, интерфейс, документация.

1.0.0 выходит, когда команды, настройки и форматы файлов объявлены стабильными.

### Шаги

1. В `CHANGELOG.md` переименуйте `## [Unreleased]` в `## [<version>] - <date>`, добавьте новый пустой
   `## [Unreleased]` и обновите ссылки внизу. Ту же версию запишите в `VERSION`.
2. Сборка, закрепление, коммит, публикация:

   ```sh
   make release   # dist/ для четырёх платформ; shared/release.js и его копии в модах называют этот dist/
   git add -A && git commit -m "Release $(cat VERSION)" && git push
   make publish   # gh release create v<VERSION> с архивами и SHA256SUMS этого dist/, тег на этот коммит
   ```

`make release` и `make publish` отказывают, если в `CHANGELOG.md` нет раздела для `VERSION`; релиз на GitHub
берёт описание из этого раздела. `make publish` отказывает и тогда, когда `release.js` не называет текущий
`dist/`, есть незакоммиченное или коммит не запушен. `make install` и `make check` пересобирают `dist/` только
для этого компьютера: после них снова `make release` (сборка воспроизводима, `release.js` не изменится).
Галерея Herdr находит репозиторий по теме `herdr-layout`
(`gh repo edit antaresgdf/herdr-tools --add-topic herdr-layout`) и показывает его в течение часа.
