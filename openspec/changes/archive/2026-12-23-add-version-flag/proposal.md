# Proposal

Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#54

## Why

По скачанному бинарнику нельзя узнать его версию: `--version` завершается
ошибкой о неизвестном флаге, а сама версия видна только в ответе сервера
на `initialize`.

## What Changes

- Флаг `--version` печатает `llm-wiki-mcp <версия>` в stdout и завершает
  процесс с кодом 0. Вики и другие настройки не нужны.
- Выпуск до публикации проверяет, что собранный бинарник называет версию тега.

Вне рамок: переменная окружения, коммит и дата сборки в выводе, `--help`.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `server-runtime`: вывод версии.

## Impact

`internal/config/config.go`, `cmd/llm-wiki-mcp/main.go` и тесты,
`release.yml`, `README.md`, `docs/install.md`, `CHANGELOG.md`. Поведение
сервера и его инструменты не меняются.
