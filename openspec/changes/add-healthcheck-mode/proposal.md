# Proposal

Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#24

## Why

У сервиса `mcp` в `deploy/compose.yml` нет healthcheck. Поэтому
`docker compose up -d --wait` и зависимые сервисы считают его готовым сразу
после запуска процесса, а ревизия вики, которая не проходит OKF, не видна
в `docker compose ps`. Образ собран `FROM scratch`: оболочки и `curl` в нём
нет, поэтому проверку должен выполнять сам бинарник.

## What Changes

- Новый флаг `--healthcheck`: процесс не запускает сервер, а один раз
  запрашивает `/healthz` уже работающего сервера и завершается с кодом
  0 или 1. Адрес берётся из `--addr`/`WIKI_ADDR`.
- Сервис `mcp` в `deploy/compose.yml` получает `healthcheck` с этим флагом.
- `scripts/smoke_deploy.py` проверяет переходы `healthy` → `unhealthy` →
  `healthy` и запуск зависимого сервиса по `service_healthy`.
- Документация описывает состояния и то, что происходит с зависимыми
  сервисами при `unhealthy`.

Вне рамок: `HEALTHCHECK` в самом образе, перезапуск по `unhealthy`,
публикация порта (#23). Ответы `/healthz` не меняются.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `server-runtime`: режим однократной проверки готовности.
- `server-distribution`: состояние здоровья сервиса `mcp` в комплекте.

## Impact

`internal/config`, `cmd/llm-wiki-mcp`, `deploy/compose.yml`,
`scripts/smoke_deploy.py`, `scripts/test_distribution.py`, `README.md`,
`docs/deploy.md`, `docs/docker.md`, `docs/operations.md`,
`docs/development.md`, `CHANGELOG.md`. Новых зависимостей нет.

Новый шаблон требует образ с флагом `--healthcheck`. С образом 0.2.0
и старше контейнер работает, но всегда `unhealthy`.
