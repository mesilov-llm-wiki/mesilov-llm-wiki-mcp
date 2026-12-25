# mesilov-llm-wiki-mcp

MCP-сервер даёт клиентам доступ на чтение к одной локальной LLM Wiki.
Модель и Git остаются на стороне клиента и оператора. Встроенной
аутентификации нет: допущенный клиент видит всю опубликованную область
вики, доступ ограничивайте сетью или прокси.

## Требования к вики

В корне вики нужны каталог `knowledge/` и `index.md` с версией OKF 0.3
в YAML-шапке. Без неё сервер не запустится.

```markdown
---
okf_version: "0.3"
---
# Wiki
```

## Запуск

```sh
docker run --rm --user "$(id -u):$(id -g)" -p 127.0.0.1:8080:8080 \
  -v "$PWD/wiki:/wiki:ro" \
  ghcr.io/mesilov-llm-wiki/mcp:latest --wiki /wiki --addr 0.0.0.0:8080
```

Проверка: `curl -i http://127.0.0.1:8080/healthz` возвращает 200.
Для сервера, который сам забирает вики из Git и отдаёт её LiteLLM Proxy,
используйте готовый комплект [`deploy/`](deploy/), инструкция —
в [docs/deploy.md](docs/deploy.md).
Образ собран для Linux amd64 и arm64. Для воспроизводимости закрепите
версию вместо `latest`, список — в [Releases](https://github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/releases).
Подробности об образе — в [docs/docker.md](docs/docker.md).

## Подключение клиента

Streamable HTTP, адрес `http://127.0.0.1:8080/mcp`:

```json
{"mcpServers":{"team":{"type":"http","url":"http://127.0.0.1:8080/mcp"}}}
```

stdio — клиент сам запускает контейнер:

```json
{"mcpServers":{"team":{"command":"docker","args":["run","-i","--rm","-v","/srv/team:/wiki:ro","ghcr.io/mesilov-llm-wiki/mcp:latest","--transport","stdio","--wiki","/wiki"]}}}
```

## Инструменты

| Инструмент | Назначение |
|---|---|
| `wiki_overview` | Индекс, схема, памятка для модели, статусы статей |
| `wiki_search` | Поиск по статьям (`knowledge`), первоисточникам (`raw`) или всему (`all`) |
| `wiki_read` | Чтение страницы или пакета страниц со сносками и входящими ссылками |
| `report_gap` | Запись пробела в знаниях, только с `--report-gaps` |

Примеры вызовов и ограничения — в [docs/tools.md](docs/tools.md).

## Настройки

Флаги имеют приоритет над переменными окружения.

| Флаг | Переменная | По умолчанию |
|---|---|---|
| `--wiki` | `WIKI_ROOT` | обязательный путь |
| `--name` | `WIKI_NAME` | имя каталога |
| `--description` | `WIKI_DESCRIPTION` | пусто |
| `--base-url` | `WIKI_BASE_URL` | пусто, без [адресов страниц](docs/tools.md#адреса-страниц) |
| `--raw-url` | `WIKI_RAW_URL` | пусто, без [адресов картинок](docs/tools.md#картинки-в-ответе) |
| `--files-url` | `WIKI_FILES_URL` | пусто, без [раздачи картинок](docs/operations.md#раздача-картинок) |
| `--files-secret-file` | `WIKI_FILES_SECRET_FILE` | обязателен при `--files-url` |
| `--files-addr` | `WIKI_FILES_ADDR` | `127.0.0.1:8082` при `--files-url` |
| `--serve-documents` | `WIKI_SERVE_DOCUMENTS` | `false`, без [раздачи документов](docs/operations.md#раздача-документов) |
| `--documents-max-mb` | `WIKI_DOCUMENTS_MAX_MB` | `100`, предел размера документа в мегабайтах |
| `--read-images` | `WIKI_READ_IMAGES` | `false`, модель [не видит сами картинки](docs/tools.md#картинки-для-модели) |
| `--transport` | `WIKI_TRANSPORT` | `http`, также `stdio` |
| `--addr` | `WIKI_ADDR` | `127.0.0.1:8080` |
| `--allow-any-host` | `WIKI_ALLOW_ANY_HOST` | `false`, защита Host включена |
| `--report-gaps` | `WIKI_REPORT_GAPS` | `false` |
| `--gap-log` | `WIKI_GAP_LOG` | обязателен при `--report-gaps` |
| `--analytics` | `WIKI_ANALYTICS` | `off`, также `pages` и `queries`, см. [docs/analytics.md](docs/analytics.md) |
| `--analytics-log` | `WIKI_ANALYTICS_LOG` | обязателен при `pages` и `queries` |
| `--healthcheck` | нет | проверить работающий сервер и выйти, см. [docs/docker.md](docs/docker.md#проверка-здоровья) |
| `--version` | нет | показать версию и выйти |

## Документация

- [Установка без Docker](docs/install.md): бинарники и сборка из исходников
- [Развёртывание для LiteLLM](docs/deploy.md): Docker Compose, вики из Git без перезапуска
- [Docker-образ](docs/docker.md)
- [Инструменты](docs/tools.md)
- [Эксплуатация](docs/operations.md): обновление вики, журналы, `report_gap`, прокси
- [Продуктовая аналитика](docs/analytics.md): кто пользуется вики, что читают, что ищут и чего не хватает
- [Поиск](docs/search.md): устройство, регрессионная проверка, замеры
- [Совместимость с клиентами](docs/compatibility.md)
- [Разработка и выпуск](docs/development.md)
- [Журнал изменений](CHANGELOG.md)
