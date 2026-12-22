# Tasks

## 1. Режим `--healthcheck`

- [x] 1.1 Добавить флаг в `internal/config` с ранним выходом без корня вики и ошибкой для `stdio`; проверка: тесты конфигурации на адрес из флага и `WIKI_ADDR`, отсутствие корня, `stdio`
- [x] 1.2 Добавить запрос к `/healthz` в `cmd/llm-wiki-mcp` до создания журнала и сервера; проверка: тесты на 200, 503, закрытый порт, тайм-аут, перенаправление, `HTTP_PROXY` и подстановку loopback для пустого хоста, `0.0.0.0` и `::`
- [x] 1.3 Описать флаг в `README.md` и `docs/docker.md`, включая пример для собственного compose; проверка: ссылки ведут на существующие разделы

## 2. Комплект `deploy/`

- [x] 2.1 Добавить `healthcheck` сервису `mcp` в `deploy/compose.yml`; проверка: `scripts/test_distribution.py` сверяет команду, `docker compose config` проходит
- [x] 2.2 Расширить `scripts/smoke_deploy.py`: `up -d --wait`, `healthy`, запуск зависимого сервиса по `service_healthy`, коммит без версии OKF → `unhealthy`, исправление → `healthy` без перезапуска; проверка: зелёный CI
- [x] 2.3 Описать в `docs/deploy.md` и `docs/operations.md` состояния, зависимые сервисы при `unhealthy` и требование к версии образа, в `docs/development.md` — новую проверку, в `CHANGELOG.md` — запись в `[Unreleased]`; проверка: описание совпадает с результатом 2.2

## 3. Общая проверка

- [x] 3.1 Прогнать проверки из `AGENTS.md` и `openspec validate add-healthcheck-mode --strict`; проверка: все команды завершаются с кодом 0
