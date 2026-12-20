# Инструменты

| Инструмент | Пример аргументов | Что проверить |
|---|---|---|
| `wiki_overview` | `{"include_status":true}` | Индекс, схема, памятка, группы статусов и отдельный счётчик устаревания |
| `wiki_search` | `{"query":"отчёт по SMM","limit":5}` | Пути статей, фрагменты и подсказки глоссария. Для первоисточников добавьте `"scope":"raw"` или `"scope":"all"` |
| `wiki_read` | `{"path":"knowledge/analytics/results-review.md","offset":119,"limit":1}` | Сноска `[^report-template]` и путь к основанию |
| `wiki_read` | `{"path":"raw/2026-11-30-smm-bible-6786b39/docs/templates/report.md","include_backlinks":true}` | Текст источника и статьи, которые на него ссылаются |
| `wiki_read` | `{"paths":["knowledge/analytics/results-review.md","knowledge/operations/period-review-and-handover.md"]}` | Общая оценка в `structuredContent.okf_scan` и три блока в `content` |
| `report_gap` | `{"question":"Какие сроки согласования?","reason":"not_found"}` | Появляется только с `--report-gaps`, см. [operations.md](operations.md#журнал-пробелов) |

Примеры путей относятся к вики Hexlet SMM Bible, см.
[search.md](search.md#регрессионная-проверка).

## Ограничения `wiki_read`

Предел текста составляет 50 000 символов, в пакете он делится между
уникальными страницами. Для продолжения используйте отдельный `path` и
указанный в результате `offset`. Для каталогов и вложений оценка равна
`null`. Содержимое двоичных файлов сервер не выдаёт.

## Памятка для модели

Памятка, которую сервер отдаёт клиенту, встроена в бинарник. Сервер
не читает правила из обслуживаемой вики, в том числе из `.agents/skills/`.
Как она устроена и обновляется — в [development.md](development.md#политика-чтения).
