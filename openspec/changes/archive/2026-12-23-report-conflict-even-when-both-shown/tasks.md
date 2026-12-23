# Tasks

## 1. Памятка

- [x] 1.1 Добавить в `TestGapInstructions` правила «обе позиции» и «вики уже отметила расхождение», затем оговорку к `conflicting` в `internal/server/gaps.md`; проверка: `go test ./internal/server` падает до правки памятки и проходит после
- [x] 1.2 Добавить запись в раздел `Unreleased` файла `CHANGELOG.md`; проверка: `git diff --check`
- [x] 1.3 Прогнать проверки из `AGENTS.md` и закоммитить правку; проверка: все команды завершаются с кодом 0, рабочее дерево чистое

## 2. Прогон

- [x] 2.1 Провести 39 сессий по таблице из `design.md`; проверка: у каждой попытки есть `result.yaml` без ошибки провайдера и с `mcp_dirty: false`
- [x] 2.2 Сверить итоги с условиями принятия из `design.md`; проверка: все четыре выполнены, иначе остановиться и спросить разработчика
- [x] 2.3 Записать отчёт `testdata/jtbd/gap-conflict-0.3.0.md` и сослаться на него из `testdata/jtbd/README.md`; проверка: числа совпадают с `result.yaml`

## 3. Общая проверка

- [x] 3.1 Повторить проверки из `AGENTS.md` и `openspec validate report-conflict-even-when-both-shown --strict`; проверка: все команды завершаются с кодом 0

## Workflow follow-up

- Архивировать change в этой же ветке.
- Открыть PR в `main` с `Closes #37` и milestone `v0.3.0`.
