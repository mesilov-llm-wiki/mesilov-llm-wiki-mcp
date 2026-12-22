# Proposal

Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#23

## Why

`deploy/compose.yml` всегда публикует порт MCP на хосте. Если LiteLLM
работает на том же Docker-хосте, порт не нужен, но через него любой
процесс хоста читает вики в обход виртуальных ключей: своей аутентификации
у сервера нет. Сейчас порт приходится убирать своим файлом
с `ports: !reset []`, а в `docs/deploy.md` такая схема не описана.

## What Changes

- **BREAKING:** `deploy/compose.yml` больше не публикует порт MCP.
- Новый подключаемый файл `deploy/compose.publish.yml` публикует порт
  на `MCP_PUBLISH:MCP_PORT`, по умолчанию `127.0.0.1:8080`. Он добавляется
  в `COMPOSE_FILE`, как `compose.ssh.yml` и `compose.https.yml`.
- `docs/deploy.md` описывает обе схемы: LiteLLM на том же хосте (`include`,
  общая сеть, адрес `http://mcp:8080/mcp`) и на отдельном хосте
  (`compose.publish.yml`), а также переход для существующих установок.
- `scripts/smoke_deploy.py` проверяет обе схемы.

Вне рамок: LiteLLM в составе комплекта, аутентификация сервера, общая
сеть между отдельными Compose-проектами, журнал пробелов (#30).

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `server-distribution`: порт MCP публикуется только по явному выбору
  оператора, описана работа с LiteLLM в той же сети Compose.

## Impact

`deploy/compose.yml`, `deploy/compose.publish.yml`, `deploy/.env.example`,
`scripts/smoke_deploy.py`, `scripts/test_distribution.py`,
`docs/deploy.md`, `docs/development.md`, `CHANGELOG.md`. Код сервера
и образ не меняются.

Установки, где LiteLLM обращается по IP хоста, после обновления шаблона
потеряют доступ, пока в `COMPOSE_FILE` не добавлен `compose.publish.yml`.
