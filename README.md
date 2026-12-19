# mesilov-llm-wiki-mcp
MCP for llm-wiki

## Регрессионная проверка поиска

Запускайте из корня проекта. Для подготовки снимка нужны Git, Python 3.12+
и PyYAML. Можно передать `--wiki /путь/к/клону`, чтобы использовать уже
скачанный репозиторий. Каталог назначения должен быть новым.

```sh
python3 scripts/prepare_search.py runs/hexlet
GOLDEN_WIKI_ROOT="$PWD/runs/hexlet" GOLDEN_RESULTS="$PWD/runs/current.json" go test -count=1 -v -run '^TestGolden$' ./internal/search
python3 ../llm-wiki-tests/scripts/suite.py score runs/current.json
```

Для сравнения добавьте к последней команде `--previous runs/previous.json`.
Подготовьте обе выдачи на одном снимке и тех же 60 вопросах. Скрипт оценки
и его зависимости описаны в [общем наборе](testdata/jtbd/README.md).

На Hexlet `c33a058` базовое ранжирование дало 38/60 (63,3%).
Прямые вопросы 9/15, перефразировки 5/15, синонимы 9/15, термины 15/15.
Порог 48/60 не достигнут. Параллельный обход дал те же списки путей.

На Linux amd64 с четырьмя виртуальными CPU поиск по 2 000 файлам
(около 20 МБ) занял 556 мс. Чтение и разбор одной страницы заняли
1,24 мс, с входящими ссылками 2,40 с. Измерения относятся к операциям
с файлами без транспорта и модели. Повторить замер можно командой
`go test -run '^$' -bench=Search -benchtime=2x ./internal/search`.
