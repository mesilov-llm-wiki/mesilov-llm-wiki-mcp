# Proposal

Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#39

## Why

LiteLLM в организации работает на другом хосте, а порт MCP-сервера
публикуется без аутентификации и TLS. Для 5–10 вики это ещё и столько же
портов и правил файрвола. Два описанных способа подключения путают
администраторов: нужна одна схема, одинаковая для одной вики и для десяти.

## What Changes

- **BREAKING**: `deploy/` делится на `deploy/proxy` (один на хост)
  и `deploy/wiki` (по каталогу на вики).
- Прокси Caddy публикует один порт, проверяет общий токен, по умолчанию
  работает с TLS и по пути `/<имя>/mcp` находит вики. Его конфигурация
  не зависит от списка вики.
- **BREAKING**: `compose.publish.yml` убран, порт MCP на хосте
  не публикуется. Файл в выпуски не попадал, в 0.2.0 порт публиковал
  базовый файл.
- Новая обязательная `WIKI_SLUG` — имя вики в адресе, уникальное на хосте.
- `docs/deploy.md` описывает только эту схему. Вариант с LiteLLM на том же
  хосте через `include` удалён.
- CI проверяет токен, маршрутизацию, уникальность имён, независимость вики
  и TLS.

Вне рамок: разные токены для разных вики (права задают ключи LiteLLM),
выпуск и продление сертификатов, несколько хостов.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `server-distribution`: комплект из прокси и вики, токен, TLS; удалены
  публикация порта MCP и подключение через `include`.

## Impact

`deploy/`, `.gitignore`, `scripts/smoke_deploy.py`, `scripts/smoke_proxy.py`,
`scripts/test_distribution.py`, `.github/workflows/check.yml`,
`docs/deploy.md`, `docs/analytics.md`, `docs/development.md`,
`docs/compatibility.md`, `CHANGELOG.md`. Новая зависимость комплекта —
официальный образ Caddy. Поведение сервера и его образ не меняются.
