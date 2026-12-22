# Proposal

Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#5

## Why

В `Dockerfile` не задан `USER`, поэтому образ `ghcr.io/mesilov-llm-wiki/mcp`
без `--user` запускает сервер от root. Серверу root не нужен: порт 8080
выше 1024, вики монтируется только для чтения, а пишет он только журнал
`report_gap` в отдельный каталог. Root в контейнере нарушает CIS Docker
Benchmark 4.1, на него ругаются hadolint DL3002, Trivy и Checkov, а под
с `runAsNonRoot: true` и профилем PSS `restricted` без явного
`runAsUser` не запустится.

## What Changes

- Финальная стадия `Dockerfile` получает `USER 65532:65532`: числовой
  UID, потому что в `scratch` нет `/etc/passwd`, а `runAsNonRoot`
  проверяет именно число. 65532 — принятое значение `nonroot`
  в distroless и Chainguard.
- **BREAKING:** без `--user` процесс больше не читает вики без прав
  чтения для «прочих» и не пишет журнал в каталог, недоступный UID 65532.
  Изменение отмечается в `CHANGELOG.md` для `v0.2.0`.
- `scripts/smoke_image.py` проверяет пользователя образа и запуск без
  `--user` на вики с правами `o+r`. `scripts/test_distribution.py`
  проверяет `USER` в `Dockerfile`.
- `docs/docker.md` описывает пользователя по умолчанию, требования
  к правам вики и каталога журнала и когда нужен `--user`.
- Комплект `deploy/` не меняется: он явно задаёт обоим сервисам
  UID 65533, общий с git-sync.

## Capabilities

### Modified Capabilities

- `server-distribution`: образ запускает сервер от непривилегированного
  пользователя.

## Impact

`Dockerfile`, `scripts/smoke_image.py`, `scripts/test_distribution.py`,
`docs/docker.md`, `CHANGELOG.md`. Код сервера не меняется.
