#!/bin/sh
# Снимает экраны mockups.html в PNG (2x). Нужен Google Chrome.
set -eu
cd "$(dirname "$0")"
CHROME="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
shot() { # имя ширина высота
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=2 \
    --window-size="$2,$3" --screenshot="$PWD/$1.png" "file://$PWD/mockups.html#$1" >/dev/null 2>&1
}
shot window 1440 900
shot panel-views 1340 860
shot panel-states 1340 700
shot dialog-overview 800 680
shot dialog-automations 1560 680
shot dialog-memory 800 680
shot new-bot 1560 680
shot dialog-tools-channels 1560 680
shot first-run 1440 760
