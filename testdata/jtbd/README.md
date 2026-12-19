# Общие проверки чтения llm-wiki

[Каталог J01–J32](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/67f0f29d83c876c08f516b3219784456dd6342a6/jtbd/README.md)
и вопросы с критериями хранятся в `llm-wiki-tests`.
Для этой версии MCP закреплён коммит `67f0f29d83c876c08f516b3219784456dd6342a6`.

- [Снимок Hexlet и версия сканера](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/67f0f29d83c876c08f516b3219784456dd6342a6/fixtures/hexlet-smm-bible.yaml)
- [Подготовка копий и порядок парного прогона](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/67f0f29d83c876c08f516b3219784456dd6342a6/README.md)
- [Пример проверки устаревшей страницы](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/67f0f29d83c876c08f516b3219784456dd6342a6/jtbd/J17-01.yaml)
- [Шаблон отчёта](https://github.com/mesilov-llm-wiki/llm-wiki-tests/blob/67f0f29d83c876c08f516b3219784456dd6342a6/jtbd/report.md)

Обновляйте сценарии в общем репозитории. При смене версии сверяйте
[локальные вопросы поиска](../golden/hexlet-smm-bible.yaml) и
[контракт чтения](../contracts/wiki-read-output.schema.json) с файлами
`golden/search/hexlet-smm-bible.yaml` и `schemas/wiki-read-output.schema.json`
выбранного коммита.
