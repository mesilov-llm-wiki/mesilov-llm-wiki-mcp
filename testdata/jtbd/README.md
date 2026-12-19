# Общие проверки чтения llm-wiki

[Каталог J01–J32](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/46b24c3f304703f2606a3b280cf3ebf6722a6438/jtbd/README.md)
и вопросы с критериями хранятся в `llm-wiki-tests`.
Для этой версии MCP закреплён коммит `46b24c3f304703f2606a3b280cf3ebf6722a6438`.

- [60 вопросов для регрессионной проверки поиска](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/46b24c3f304703f2606a3b280cf3ebf6722a6438/golden/search/hexlet-smm-bible.yaml)
- [Снимок Hexlet и версия сканера](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/46b24c3f304703f2606a3b280cf3ebf6722a6438/fixtures/hexlet-smm-bible.yaml)
- [Подготовка копий и порядок парного прогона](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/46b24c3f304703f2606a3b280cf3ebf6722a6438/README.md)
- [Пример проверки устаревшей страницы](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/46b24c3f304703f2606a3b280cf3ebf6722a6438/jtbd/J17-01.yaml)
- [Шаблон отчёта](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/46b24c3f304703f2606a3b280cf3ebf6722a6438/jtbd/report.md)

Обновляйте сценарии в общем репозитории. При смене версии сверяйте
[локальные вопросы поиска](../golden/hexlet-smm-bible.yaml) и
[контракт чтения](../contracts/wiki-read-output.schema.json) с файлами
`golden/search/hexlet-smm-bible.yaml` и `schemas/wiki-read-output.schema.json`
выбранного коммита.
