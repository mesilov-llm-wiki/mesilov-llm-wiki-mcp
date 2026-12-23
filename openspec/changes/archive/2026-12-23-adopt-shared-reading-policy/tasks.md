# Tasks

## 1. Общая политика в навыке

- [x] 1.1 Провести в `llm-wiki-skill` отдельную issue и PR с добавлениями из `design.md`; проверка: PR влит, полный SHA записан в `design.md`

## 2. Копия политики

- [x] 2.1 Заменить `internal/server/reading-policy.md` файлом из этого коммита и записать `origin` и `commit` в `reading-policy.source`; проверка: `cmp` по `docs/development.md` завершается с кодом 0
- [x] 2.2 В `policy_test.go` перевести проверяемые правила на русский текст, включая пять правил из таблицы `design.md`, и убрать ветку `origin: local`; проверка: `go test ./internal/server` проходит, а с прежним `reading-policy.source` падает
- [x] 2.3 Обновить `docs/development.md`, `testdata/jtbd/README.md` и `CHANGELOG.md`; проверка: `grep -rn "origin: local" docs testdata/jtbd/README.md internal` ничего не находит, `git diff --check` проходит

## 3. Приёмка

- [x] 3.1 После merge #27 влить `origin/main` в ветку и сверить `instructions.md` с политикой; проверка: повторов нет, `go test ./...` проходит
- [x] 3.2 Провести парный прогон из `design.md` и английские вопросы; проверка: у каждой попытки есть `result.yaml` без ошибки провайдера, выполнены условия принятия, иначе остановиться. Итог: оценены 60 сессий из 66, остановились, разработчик разрешил слияние (`design.md`), остаток перенесён в #53
- [x] 3.3 Записать отчёт в `testdata/jtbd/` и сослаться на него из `README.md` каталога; проверка: числа совпадают с `result.yaml`

## 4. Общая проверка

- [x] 4.1 Прогнать проверки из `AGENTS.md` и `openspec validate adopt-shared-reading-policy --strict`; проверка: все команды завершаются с кодом 0
