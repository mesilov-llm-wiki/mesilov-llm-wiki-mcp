# Tasks

## 1. Флаг

- [ ] 1.1 Добавить `--version` в `internal/config` до проверки остальных настроек и вывод `server.Version` в `main.go`; проверка: тест запускает бинарник, собранный с `-X …server.Version=1.2.3` и без него, в пустом окружении и с неверными переменными, сверяет stdout, stderr и код
- [ ] 1.2 Описать флаг в таблице `README.md`, в `docs/install.md` и `CHANGELOG.md`; проверка: команда из `docs/install.md` выполнена на локальной сборке

## 2. Выпуск

- [ ] 2.1 В `release.yml` после сборки бинарников сравнить вывод `llm-wiki-mcp-linux-amd64 --version` с тегом; проверка: та же команда проходит локально после `scripts/build-binaries.sh 0.3.0` и падает для другой версии

## 3. Общая проверка

- [ ] 3.1 Прогнать проверки из `AGENTS.md` и `openspec validate add-version-flag --strict`; проверка: все команды завершаются с кодом 0, CI на PR зелёный
