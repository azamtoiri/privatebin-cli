# pbcli

Консольный клиент для [PrivateBin](https://privatebin.info/): отправляет текст из
файла, аргумента или stdin и печатает ссылку на пасту.

PrivateBin — zero-knowledge pastebin: сервер хранит только зашифрованные данные.
`pbcli` шифрует текст локально (AES-256-GCM + PBKDF2-SHA256), а ключ
расшифровки передаётся только во фрагменте ссылки (`#...`) и на сервер не уходит.
Используется официальный JSON API (PrivateBin ≥ 1.3).

## Установка

### Готовый бинарник

Скачайте архив под свою ОС со страницы
[Releases](https://github.com/azamtoiri/privatebin-cli/releases) (Linux, macOS,
Windows; amd64 и arm64), распакуйте и положите `pbcli` в каталог из `$PATH`.
Контрольные суммы — в `checksums.txt`.

```sh
tar -xzf pbcli_0.0.1_linux_amd64.tar.gz pbcli
mv pbcli ~/.local/bin/
```

### Из исходников

Нужен Go 1.27+.

```sh
git clone https://github.com/azamtoiri/privatebin-cli.git privatebin-cli
cd privatebin-cli
go build -o pbcli .
mv pbcli ~/.local/bin/   # или любой каталог из $PATH
```

## Быстрый старт

```sh
pbcli notes.txt
# https://privatebin.net/?a1b2c3d4e5f6a7b8#<ключ>
# Delete URL: https://privatebin.net/?pasteid=a1b2c3d4e5f6a7b8&deletetoken=...
```

В stdout печатается только ссылка на пасту, ссылка для удаления — в stderr.
Поэтому `pbcli notes.txt | pbcopy` скопирует ровно ссылку.

## Откуда берётся текст

За один запуск используется ровно один источник:

| Источник | Пример |
|---|---|
| Файл | `pbcli notes.txt` |
| Аргумент | `pbcli --content "hello"` |
| stdin | `echo "hello" \| pbcli` или `pbcli - < notes.txt` |

- Файл и `--content` одновременно — ошибка.
- Если ничего не передано и stdin — это терминал, `pbcli` сразу завершится с
  подсказкой, а не будет ждать ввода.
- Текст отправляется как есть (перевод строки от `echo` сохраняется).
- Пустой ввод и бинарные (не UTF-8) файлы — ошибка.

## Флаги

| Флаг | Кратко | По умолчанию | Описание |
|---|---|---|---|
| `--content` | | — | Текст пасты прямо в аргументе |
| `--duration` | `-d` | `1w` | Срок жизни пасты |
| `--format` | `-f` | `txt` | Формат: `txt`, `code`, `md`, `auto` |
| `--password` | `-p` | — | Пароль (виден в истории shell и `ps`) |
| `--password-prompt` | `-P` | `false` | Ввести пароль с клавиатуры без отображения |
| `--burn` | `-b` | `false` | Удалить после прочтения |
| `--url` | `-u` | `https://privatebin.net/` | Адрес инстанса PrivateBin |
| `--config` | | см. ниже | Путь к файлу конфигурации |
| `--json` | | `false` | Вывести результат в JSON |
| `--copy` | `-c` | `false` | Скопировать ссылку в буфер обмена |
| `--proxy` | | — | Прокси: `http://host:port` или `socks5://host:port` |
| `--version` | | | Версия |
| `--help` | `-h` | | Справка |

### Срок жизни (`--duration`)

| Значение | Срок |
|---|---|
| `5m`, `5min` | 5 минут |
| `10m`, `10min` | 10 минут |
| `1h`, `1hour` | 1 час |
| `1d`, `1day` | 1 день |
| `1w`, `1week` | 1 неделя |
| `1M`, `1month` | 1 месяц |
| `1y`, `1year` | 1 год |
| `never` | бессрочно |

Администратор инстанса может ограничить набор сроков — тогда сервер вернёт
ошибку, и `pbcli` покажет её как есть.

### Формат (`--format`)

| Значение | В интерфейсе PrivateBin |
|---|---|
| `txt`, `text`, `plain` | Обычный текст |
| `code`, `src` | Исходный код (подсветка синтаксиса) |
| `md`, `markdown` | Язык разметки (Markdown) |
| `auto` | По расширению файла: `.md` → markdown, исходники → code, иначе txt |

### Пароль

Пароль добавляется к ключу из ссылки: без него пасту не открыть даже по ссылке.

```sh
pbcli secret.txt -p 'hunter2'       # удобно, но пароль останется в истории shell
pbcli secret.txt -P                 # спросит пароль, ввод не отображается
cat secret.txt | pbcli -P           # работает и с stdin: пароль читается из терминала
PBCLI_PASSWORD='hunter2' pbcli secret.txt
```

`-p` и `-P` вместе — ошибка. Пустой пароль — ошибка. В конфиг пароль не
записывается и оттуда не читается.

### Удалить после прочтения (`--burn`)

Паста удаляется после первого открытия. Ссылка выдаётся в виде `#-<ключ>` —
так превью-боты мессенджеров не «сжигают» пасту раньше получателя
(поддерживается PrivateBin новее 1.7).

## Примеры

```sh
pbcli main.go -f code -d 1d
pbcli README.md -f md --burn
pbcli --content "hello" -d 1h
echo "hello" | pbcli -d 1h
journalctl -u nginx -n 200 | pbcli -d 10m -P
pbcli notes.txt -c                                # ссылка сразу в буфере обмена
pbcli notes.txt --json | jq -r .url
pbcli notes.txt -u https://paste.example.com/     # свой инстанс
```

## Вывод

Обычный режим — одна строка в stdout:

```
https://privatebin.net/?a1b2c3d4e5f6a7b8#<ключ>
```

Ссылка для удаления (`Delete URL: ...`), сообщения и ошибки (`pbcli: ...`)
идут в stderr. Отдельной команды для удаления нет — просто откройте Delete URL.

С `--json` в stdout выводится один объект:

```json
{
  "id": "a1b2c3d4e5f6a7b8",
  "deletetoken": "...",
  "url": "https://privatebin.net/?a1b2c3d4e5f6a7b8#...",
  "delete_url": "https://privatebin.net/?pasteid=a1b2c3d4e5f6a7b8&deletetoken=...",
  "expire": "1week"
}
```

С `--copy` ссылка копируется через `pbcopy` (macOS), `wl-copy` / `xclip` / `xsel`
(Linux) или `clip.exe` (Windows). Если ни одной утилиты нет, выводится
предупреждение, но паста всё равно создаётся и код выхода — 0.

## Конфигурация

Приоритет настроек: **флаг > переменная окружения > файл конфигурации > встроенное значение**.

Файл ищется так (берётся первый подходящий):

1. `--config <путь>`
2. `$PBCLI_CONFIG`
3. `$XDG_CONFIG_HOME/pbcli/config.yaml`, иначе `~/.config/pbcli/config.yaml`

Отсутствие файла — не ошибка. Неизвестный ключ или неверное значение — ошибка.

```yaml
# ~/.config/pbcli/config.yaml
url: https://privatebin.net/
duration: 1w
format: txt
burn: false
size_limit: 10MiB
timeout: 30s
proxy: socks5://127.0.0.1:1080
```

`burn: true` в конфиге можно отключить для одного запуска через `--burn=false`.

### Переменные окружения

| Переменная | Что задаёт |
|---|---|
| `PBCLI_URL` | `url` |
| `PBCLI_DURATION` | `duration` |
| `PBCLI_FORMAT` | `format` |
| `PBCLI_PROXY` | `proxy` |
| `PBCLI_PASSWORD` | пароль (только через env) |
| `PBCLI_CONFIG` | путь к конфигу |

### Прокси

```sh
pbcli notes.txt --proxy http://proxy.corp.local:3128
pbcli notes.txt --proxy socks5://127.0.0.1:9050          # Tor
PBCLI_PROXY=socks5://user:pass@10.0.0.1:1080 pbcli notes.txt
```

- Формат: `<http|socks5>://[user:password@]host:port`; порт обязателен,
  путь/query не допускаются. Спецсимволы в логине/пароле — percent-encoding.
- Если `proxy` задан (флаг / `PBCLI_PROXY` / конфиг), он используется для всех
  запросов, а `HTTPS_PROXY` / `NO_PROXY` игнорируются. Иначе работают стандартные
  `HTTPS_PROXY` / `NO_PROXY`. Пустое значение (`--proxy ""`) = «не задано».
- С `socks5://` имя хоста инстанса резолвит прокси, а не локальный DNS (нет DNS-утечек).
- Пароль прокси никогда не выводится в ошибках. В `config.yaml` он хранится
  открытым текстом — лучше `PBCLI_PROXY` или права `0600` на файл.

## Ограничения

- Размер текста — до `size_limit` (по умолчанию 10 MiB, как на сервере);
  проверяется до отправки.
- Только `https://` (кроме `localhost` / `127.0.0.1` для локальных тестов).
- На privatebin.net действует лимит запросов: 1 паста в 60 секунд с одного IP
  (у других инстансов по умолчанию — 1 в 10 секунд, настраивается админом).
- Только текст: вложения (картинки, бинарные файлы) не поддерживаются.
- Чтение и расшифровка паст из CLI пока не поддерживаются.

## Коды выхода

| Код | Значение |
|---|---|
| 0 | Успех |
| 1 | Ошибка использования: неверный флаг, нет файла, пустой ввод, превышен размер |
| 2 | Сетевая ошибка / ошибка HTTP |
| 3 | Сервер вернул ошибку API |

## Разработка

```sh
go test ./...
go vet ./...
go build -o pbcli .
```

Документация:

- [docs/specs/cli.md](docs/specs/cli.md) — спецификация
- [docs/adr/](docs/adr/) — архитектурные решения

### CI и релизы

- `.github/workflows/ci.yml` — на push в `main` и PR: gofmt, `go vet`,
  `go test -race` (Linux, macOS), golangci-lint и пробная сборка релиза
  (`goreleaser release --snapshot`).
- `.github/workflows/release.yml` — на push тега `v*` собирает бинарники через
  GoReleaser (`.goreleaser.yaml`) и публикует GitHub Release с архивами и
  `checksums.txt`. Версия (`pbcli --version`) берётся из тега.

Выпуск релиза:

```sh
git tag v0.0.1
git push origin v0.0.1
```
