# herdr-tools

Окружение для [Herdr](https://herdr.dev): мультирепо-проекты `ws`, редактор кода, сайдбар с группировкой
по проектам, настройки агентов и лимиты планов. Репозиторий устроен как домашняя папка Herdr
(`layouts/`, `mods/`, `keys.json`), поэтому папку мода можно скопировать в `~/.config/herdr-app/mods/` как есть.

## Установка

Релизы есть для macOS и Linux, на arm64 и amd64. Windows не поддерживается. `install.sh` сам выбирает архив
по `uname -sm`. CLI, `rg`, демон языковых серверов и Node приходят в релизе. Источник релиза — папка
(её собирает `make dist`) или https-адрес с теми же файлами.

| | macOS | Linux с окном Herdr | Linux без окна (сервер) |
|---|---|---|---|
| Что ставится | всё | всё | только CLI |
| Как | `sh install.sh` | `sh install.sh` | `herdr-tools install -on` с основной машины |
| Herdr 0.1.21 | нужен | нужен | не нужен |

### macOS

1. Поставьте Herdr 0.1.21 и запустите его один раз: он создаёт `keys.json` и `installed.json`.
   Проверьте, что `herdr-app` и `hc` есть в `PATH`.
2. Поставьте `git`: `xcode-select --install`. `sh`, `tar`, `shasum` и `curl` в macOS уже есть.
3. Поставьте релиз и включите layout:

   ```sh
   sh install.sh /path/to/dist                           # папка релиза
   sh install.sh https://example.com/herdr-tools/0.5.1   # или https-адрес
   herdr-app do layout.switch --name herdr-ws
   ```

4. Добавьте `~/.local/bin` в `PATH` для `ws` и `herdr-tools` в терминале. macOS его не добавляет:

   ```sh
   echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zprofile
   ```

Особенности macOS:

- Лимиты Claude Code: `herdr-agents` читает вход из Keychain через `/usr/bin/security`. При первом запросе
  macOS показывает диалог доступа к Keychain. Выберите «Всегда разрешать», иначе диалог будет повторяться.
- «В Корзину» в редакторе и `ws trash` вызывают `/usr/bin/trash`. Эта команда есть с macOS 15.
- Файлы и папки открывает `open`.

### Linux с окном Herdr

1. Поставьте Herdr 0.1.21 и запустите его один раз. Проверьте, что `herdr-app` и `hc` есть в `PATH`.
2. Поставьте пакеты. `git` и `curl` нужны установке, `gio` — Корзине, `xdg-open` — открытию файлов:

   ```sh
   sudo apt install git curl libglib2.0-bin xdg-utils   # Debian, Ubuntu
   sudo dnf install git curl glib2 xdg-utils            # Fedora
   ```

   `sh`, `tar` и `sha256sum` (coreutils) в этих дистрибутивах уже есть.
3. Поставьте релиз и включите layout — те же команды, что на macOS:

   ```sh
   sh install.sh /path/to/dist
   herdr-app do layout.switch --name herdr-ws
   ```

4. Проверьте `PATH`. Debian и Ubuntu добавляют `~/.local/bin` из `~/.profile`, если папка была при входе:
   выйдите из сеанса и войдите снова. В других дистрибутивах добавьте строку
   `export PATH="$HOME/.local/bin:$PATH"` в `~/.profile`.

Особенности Linux:

- Лимиты Claude Code: вход читается из `~/.claude/.credentials.json` (или из `$CLAUDE_CONFIG_DIR`).
- Node в релизе — сборка nodejs.org, ей нужна glibc. На дистрибутивах с musl (Alpine) языковые серверы
  не запустятся. `libatomic.so.1`, которой нет в минимальных системах, приходит в пакете Node.

### Linux без окна: машина для агентов

Машина, где агенты работают через `hc run --on`, получает только CLI (`ws`, `herdr-agents`, `herdr-tools`, `rg`):
без модов, layout и клавиш. Herdr на ней не нужен. На ней нужны `sh`, `tar`, `sha256sum` или `shasum` и `git`.

Ставьте с основной машины, где herdr-tools уже установлен из папки релиза:

```sh
hc machine ls                      # имя машины
herdr-tools install -on vps        # архив по частям через hc exec, сверка SHA-256 там же
herdr-tools install -on vps -source /path/to/dist   # другая папка релиза
```

Источник — только локальная папка, не URL. В папке должен быть архив той же версии для платформы машины:
`make dist` собирает все четыре. Чтобы `ws` был в терминале машины, добавьте там `~/.local/bin` в `PATH`.

### Как работает установка

`install.sh` берёт архив для этой ОС и архитектуры, сверяет его с `SHA256SUMS`, распаковывает и запускает
`herdr-tools install`. Тот сначала всё проверяет и при любой проблеме ничего не меняет:

- Herdr должен хотя бы раз запуститься с этой домашней папкой: он пишет `keys.json` и `installed.json`;
- версия Herdr должна совпасть с той, от которой сделаны клоны встроенных модов (`release.json` → `herdr`);
- мод, layout или ссылка в `~/.local/bin` с тем же именем, но не от herdr-tools, — отказ: уберите их сами.

Что ставится:

| Куда | Что |
|---|---|
| `${XDG_DATA_HOME:-~/.local/share}/herdr-tools/versions/<версия>/` | релиз: `bin/` (`ws`, `herdr-agents`, `herdr-tools`, `rg`), `lspd/`, `herdr/` |
| `…/herdr-tools/current` | ссылка на релиз в работе; моды запускают CLI отсюда, `PATH` им не нужен |
| `…/herdr-tools/lsp/` | Node и языковые серверы, по требованию (см. ниже) |
| `~/.config/herdr-app/mods/<мод>/` | шесть модов; в каждом `.herdr-tools.json` — метка владельца |
| `~/.config/herdr-app/layouts/herdr-ws.json` | layout |
| `~/.config/herdr-app/keys.json` | клавиши редактора; занятые вами не трогаются, отказ печатается |
| `~/.local/bin/ws`, `~/.local/bin/herdr-tools` | ссылки на CLI для терминала |

`HERDR_APP_HOME` и `XDG_DATA_HOME` меняют папки, как для самого Herdr. Моды находят релиз по ссылке
`~/.local/bin/herdr-tools`, поэтому им не важно, видит ли Herdr ваш `XDG_DATA_HOME`.

Если `SHA256SUMS` лежит там же, где архивы, проверка доказывает целостность, но не происхождение.
Происхождение доказывает подпись: `HERDR_TOOLS_SIGNING_KEY=<ssh-ключ> make dist` пишет `SHA256SUMS.sig`
(`ssh-keygen -Y sign`, namespace `herdr-tools`), а `HERDR_TOOLS_SIGNERS=<allowed_signers> sh install.sh DIST`
отказывает без верной подписи этим ключом. Файл `allowed_signers` (`herdr-tools <публичный ключ>`) и хэш
`SHA256SUMS` (второй аргумент `install.sh`) берутся не из той же папки, а из места, которому вы доверяете.

Ключ подписи релизов лежит в `~/.config/herdr-tools/signing/` (`release_ed25519`, права 0600; открытая часть —
`allowed_signers`). Закрытая часть не покидает эту машину: на другие машины передают только `allowed_signers`.

```sh
HERDR_TOOLS_SIGNING_KEY=~/.config/herdr-tools/signing/release_ed25519 make dist
HERDR_TOOLS_SIGNERS=/path/to/allowed_signers sh dist/install.sh dist
```

```sh
herdr-tools doctor                 # версия Herdr, CLI и их API, моды, layout, ссылки, пакеты LSP
herdr-tools uninstall              # убрать всё своё: моды с меткой, layout, свои клавиши, ссылки, данные
```

Обновление — тот же `install.sh` с новым релизом. Предыдущая версия остаётся в `versions/` для отката:
`herdr-tools install -from …/versions/<прежняя>`.

### Языковые серверы по требованию

Демон `lspd` приходит в релизе, а Node (≈45 МБ) и каждый сервер — отдельными пакетами. Когда в редакторе
открыт файл, сервера которого нет, в строке состояния появляется **LSP: install …**: клик ставит пакет
(и Node, если его ещё нет) из того же источника, что и релиз, со сверкой SHA-256. Список: `herdr-tools lsp ls`.

## Что моды делают вне окна

- Запускают программы: `git`, `sh`, `hc`, `open` (macOS) или `xdg-open` (Linux) и CLI релиза.
- `herdr-agents` читает вход Claude Code (Keychain на macOS, `~/.claude/.credentials.json` на Linux) и Codex
  (`~/.codex/auth.json`) и с этими токенами спрашивает лимиты у `api.anthropic.com` и `chatgpt.com` — так же,
  как Orca. Цены моделей берёт из `raw.githubusercontent.com` (LiteLLM). Подробно — [docs/agents.md](docs/agents.md).
- `herdr-tools lsp install` скачивает пакеты из источника релиза, если это URL.

## Состав

```
layouts/herdr-ws.json   layout «Herdr + ws»: собирает моды ниже в одно окно
keys.json               клавиши редактора, которые установка добавляет в keys.json Herdr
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
upstream/               снимки встроенных модов, от которых отошли форки
ws/                     Go: CLI ws, herdr-agents и herdr-tools (установщик)   ws/README.md
lspd/                   демон языковых серверов и его пакеты (packages/)     lspd/README.md
tools/                  dist.mjs (релизы), vendor.mjs (клоны), sync-shared.mjs, deps.json (rg и Node с SHA-256)
install.sh              установка релиза на любой машине
```

Общий модуль правят в `shared/`, затем `make sync-shared`. Копия в `mods/` начинается строкой
`// Generated from shared/…`, и `make lint` падает, если она разошлась с источником.

## Разработка

Для сборки нужны Go, Node ≥ 22, npm и make.

```sh
make lint            # копии shared/, node --check, tsc по API установленного Herdr, sh -n, gofmt и go vet
make test            # node --test, go test -race, тесты lspd
make install         # релиз для этого компьютера в dist/ и его установка через install.sh
make check           # lint, test, install, check-upstream, herdr-app check каждого мода, herdr-tools doctor
make dist            # релизы для darwin и linux, arm64 и amd64
make check-linux     # релизы Linux в контейнерах docker: удалённая установка, CLI, Node, языковые серверы
make check-upstream  # код 1, если Herdr поменял встроенные моды, от которых сделаны клоны
make sync-upstream   # после обновления Herdr: клоны заново, форки — трёхсторонним слиянием
```

Версия релиза — в `VERSION`. API между модами и CLI — `API` в `ws/internal/version` и `shared/tools.js`:
поднимайте обе вместе при любом изменении команд или JSON, которое старый мод прочитал бы неверно.
