# herdr-tools

Окружение для [Herdr](https://herdr.dev): мультирепо-проекты `ws`, редактор кода, сайдбар с группировкой
по проектам, настройки агентов и лимиты планов. Репозиторий — запись галереи Herdr: он устроен как домашняя
папка Herdr (`layouts/`, `mods/`, `keys.json`, `RECIPE.md`, `preview.png`).

![herdr-tools](preview.png)

## Установка

Нужен только [Herdr](https://herdr.dev) 0.1.21. На Linux ещё `git` и `curl` или `wget`
(`sudo apt install git curl` или `sudo dnf install git curl`).
На macOS ни Xcode, ни Command Line Tools не нужны: `git` приходит с herdr-tools, если в системе его нет.
Если до установки macOS предложит поставить Command Line Tools (так отвечает `/usr/bin/git` без них), можно отказаться.

Скопируйте строку и отдайте её агенту в Herdr (Claude Code, Codex):

```
Read ~/.config/herdr-app/AGENTS.md, then add this layout: herdr.dev/layouts/antaresgdf/herdr-tools
```

Пока записи нет в галерее, вместо адреса herdr.dev подойдёт `github.com/antaresgdf/herdr-tools`.

Агент действует по правилам галереи Herdr. Он читает файлы и предупреждает, что моды ходят в сеть и запускают
программы. Потом копирует в `~/.config/herdr-app/` layout `herdr-ws` и шесть модов из `mods/`, проверяет их
(`herdr-app check`) и включает layout. Ваш прежний layout остаётся: `ctrl-shift-l` переключает обратно.

Клавиши редактора лежат в `keys.json` в корне. Если агент не объединил их с вашими, попросите:
«merge keys.json from that repository into mine». Занятые вами клавиши он без вашего ответа не заменяет.

Дальше моды ставят программы сами. При первом запуске они находят, что CLI нет, и скачивают релиз из
[GitHub Releases](https://github.com/antaresgdf/herdr-tools/releases) — тот, что записан в `release.js` модов. Скачанный
`SHA256SUMS` должен иметь SHA-256 из `release.js`, а архив — хэш из `SHA256SUMS`. Поэтому ставятся ровно те
программы, которые названы в прочитанных агентом файлах. О ходе установки говорят уведомления Herdr.

Если установка добавила `~/.local/bin` в `PATH`, уведомление предложит перезапустить Herdr (кнопка в уведомлении):
Herdr читает `PATH` login shell при запуске, и без перезапуска его агенты и терминалы не видят `ws` и `git`.

### Что ставится

| Куда | Что |
|---|---|
| `${XDG_DATA_HOME:-~/.local/share}/herdr-tools/versions/<версия>/` | релиз: `bin/` (`ws`, `herdr-agents`, `herdr-tools`, `rg`), `lspd/`; на macOS ещё `git/` и `bin/git` |
| `…/herdr-tools/current` | ссылка на релиз в работе; моды запускают CLI отсюда |
| `…/herdr-tools/lsp/` | Node и языковые серверы, по требованию (см. ниже) |
| `~/.local/bin/ws`, `~/.local/bin/herdr-tools` | ссылки на CLI для терминала |
| `~/.local/bin/git` | только на Mac без своего `git` (нет Command Line Tools): ссылка на `git` релиза |
| профиль login shell: `~/.zprofile` (zsh); первый из `~/.bash_profile`, `~/.bash_login`, `~/.profile` (bash); `~/.profile` (остальные) | только если в `PATH` login shell нет `~/.local/bin` (или он после `/usr/bin`, когда ставится `git`): три строки с меткой `# herdr-tools`. fish не правится: установка пишет, что выполнить (`fish_add_path`) |

`git` для macOS — переносимая сборка [dugite-native](https://github.com/desktop/dugite-native) из GitHub Desktop
(git 2.56.1 и git-lfs) без Git Credential Manager. Своих паролей для HTTPS он не хранит: используйте SSH-адреса
или `gh auth setup-git`. Если позже появится системный `git`, следующая установка уберёт ссылку.
Установщик отказывает, если в `~/.local/bin` уже есть чужой файл с тем же именем.

### Другие машины

Если space открыт на машине из `hc machine ls`, моды ставят туда тот же релиз сами: архив её платформы
приходит по частям через `hc exec` и сверяется там по `SHA256SUMS`. Вручную: `herdr-tools install -on <машина>`.

### Обновление и удаление

Обновление: попросите агента добавить layout ещё раз и заменить прежние файлы. Новые моды называют новый
релиз и ставят его сами. Откат — так же, файлами прежней версии из истории репозитория: моды ставят релиз,
который называет их `release.js`.

```sh
herdr-tools doctor      # релиз, CLI и их API, git, ссылки, PATH login shell, пакеты LSP
herdr-tools uninstall   # ссылки, строки в профиле, папка данных
```

Удаление — в таком порядке. Сначала переключите layout (`ctrl-shift-l`) и удалите из `~/.config/herdr-app/`
layout `herdr-ws` и моды, как любую запись галереи. Затем `herdr-tools uninstall`. Если начать с `uninstall`,
оставшиеся моды при следующем запуске поставят релиз заново.

### Языковые серверы по требованию

Демон `lspd` приходит в релизе, а Node (≈45 МБ) и каждый сервер — отдельными пакетами. Когда в редакторе
открыт файл, сервера которого нет, в строке состояния появляется **LSP: install …**: клик ставит пакет
(и Node, если его ещё нет) из того же источника, что и релиз, со сверкой SHA-256. Список: `herdr-tools lsp ls`.

## Что моды делают вне окна

- Запускают программы: `git`, `sh`, `hc`, `open` (macOS) или `xdg-open` (Linux) и CLI релиза. Установка релиза —
  ещё `curl` или `wget`, `tar`, `shasum` или `sha256sum`; Корзина на macOS — `osascript`.
- `herdr-agents` читает вход Claude Code (Keychain на macOS, `~/.claude/.credentials.json` на Linux) и Codex
  (`~/.codex/auth.json`) и с этими токенами спрашивает лимиты у `api.anthropic.com` и `chatgpt.com` — так же,
  как Orca. Цены моделей берёт из `raw.githubusercontent.com` (LiteLLM). Подробно — [docs/agents.md](docs/agents.md).
- Ставят релиз herdr-tools с GitHub, если CLI нет или их API другой (`shared/env.js`), и пишут в `~/.local/bin`
  и, при необходимости, в профиль login shell (см. «Что ставится»).
- `herdr-tools lsp install` скачивает пакеты из источника релиза.

## Состав

```
layouts/herdr-ws.json   layout «Herdr + ws»: собирает моды ниже в одно окно
keys.json               клавиши редактора: агент объединяет их с keys.json Herdr
RECIPE.md, preview.png  запись галереи Herdr: описание для агента и снимок окна
LICENSE                 MIT
mods/
  code/                 редактор: файлы, вкладки, поиск, LSP          docs/code.md
  ws-git/               проекты ws (моно- и мультирепо), панель Repos  docs/ws-git.md
  sheet-side-ws/        форк встроенного sheet-side: пространства по проектам ws   docs/sidebar.md
  herdr-agents/         Agents settings, лимиты, активность           docs/agents.md
  sheet-tabs-ws/        клон встроенного sheet-tabs                   docs/agents.md#клоны-встроенных-модов
  new-menu-ws/          форк встроенного new-menu (меню «+»)          docs/agents.md#клоны-встроенных-модов
shared/                 модули нескольких модов; копии в mods/ пишет tools/sync-shared.mjs
  contracts.js          имена модов, блоков layout и shared-ключей, на которые моды опираются друг у друга
  tools.js, env.js      где лежат CLI релиза и как их запускать здесь и на других машинах, проверка API
  release.js            релиз, который моды ставят: версия, адрес на GitHub, SHA-256 его SHA256SUMS (пишет make release)
  bootstrap.js          скрипт установки релиза: моды запускают его, make install — тоже
upstream/               снимки встроенных модов, от которых отошли форки
ws/                     Go: CLI ws, herdr-agents, herdr-tools (установщик), herdr-git (bin/git на macOS)   ws/README.md
lspd/                   демон языковых серверов и его пакеты (packages/)     lspd/README.md
tools/                  dist.mjs (сборка), release.mjs (закрепление и публикация), bootstrap.mjs (установка dist/),
                        vendor.mjs (клоны), sync-shared.mjs, deps.json (rg, Node, git для macOS с SHA-256)
```

Общий модуль правят в `shared/`, затем `make sync-shared`. Копия в `mods/` начинается строкой
`// Generated from shared/…`, и `make lint` падает, если она разошлась с источником.

## Разработка

Для сборки нужны Go, Node ≥ 22, npm и make; для `make herdr` — rsync, для `make check-linux` — docker,
для `make publish` — `gh`.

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

### Выпуск релиза

```sh
make release   # dist/ для четырёх платформ; shared/release.js и его копии в модах называют этот dist/
git add -A && git commit -m "Release $(cat VERSION)" && git push
make publish   # gh release create v<VERSION> с архивами и SHA256SUMS этого dist/, тег на этот коммит
```

`make publish` отказывает, если `release.js` не называет текущий `dist/`, есть незакоммиченное или коммит не
запушен. `make install` и `make check` пересобирают `dist/` только для этого компьютера: после них снова
`make release` (сборка воспроизводима, `release.js` не изменится). Нужен `gh`, вошедший в GitHub. Галерея Herdr находит репозиторий по теме `herdr-layout`
(`gh repo edit antaresgdf/herdr-tools --add-topic herdr-layout`) и показывает его в течение часа.

Версия релиза — в `VERSION`. API между модами и CLI — `API` в `ws/internal/version` и `shared/tools.js`:
поднимайте обе вместе при любом изменении команд или JSON, которое старый мод прочитал бы неверно.

## Лицензия

[MIT](LICENSE). Релизы содержат чужие программы со своими лицензиями: ripgrep (MIT или Unlicense), Node (MIT),
`libatomic` из Debian (GPL с исключением для runtime-библиотек GCC) и, на macOS, git (GPL-2.0) из dugite-native:
откуда взять его исходники, сказано в `git/README` релиза.
