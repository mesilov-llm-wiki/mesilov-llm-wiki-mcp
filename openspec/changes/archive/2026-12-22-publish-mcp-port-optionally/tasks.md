# Tasks

## 1. Комплект

- [x] 1.1 Перенести `ports` из `deploy/compose.yml` в `deploy/compose.publish.yml`, обновить `deploy/.env.example`; проверка: `scripts/test_distribution.py` сверяет отсутствие порта в базовом файле, значение в новом и `.env.example`
- [x] 1.2 Расширить `scripts/smoke_deploy.py`: запуск без публикации с `tools/list` из сети Compose, затем с `compose.publish.yml`, и `docker compose config` для проекта с `include`; проверка: зелёный CI

## 2. Документация

- [x] 2.1 Описать в `docs/deploy.md` схемы «LiteLLM на том же хосте» и «на отдельном хосте», оставшиеся пути доступа, переход и строку диагностики; проверка: ссылки ведут на существующие разделы, пример `include` совпадает с проверенным в 1.2
- [x] 2.2 Отметить несовместимое изменение в `CHANGELOG.md` и дополнить описание smoke-теста в `docs/development.md`; проверка: запись называет действие для существующих установок

## 3. Общая проверка

- [x] 3.1 Прогнать проверки из `AGENTS.md` и `openspec validate publish-mcp-port-optionally --strict`; проверка: все команды завершаются с кодом 0
