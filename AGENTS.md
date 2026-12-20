# Работа агентов с mesilov-llm-wiki-mcp

## Процесс разработки — обязательно через скилл repo-maintainer

Любая работа в этом репозитории ведётся по скиллу
[repo-maintainer](.claude/skills/repo-maintainer/SKILL.md). Прочитайте его
до первого действия: в нём описан процесс разработки.

- Запросы на изменения — GitHub issues.
- Продуктовые фичи собираются в milestones по SemVer.
- Изменения кода идут через OpenSpec с трассировкой на issue.
- Каждая issue — свой git worktree.

Работа в обход скилла не допускается: без issue, вне worktree, изменение
кода без OpenSpec change.

## Worktree

Каталог `.worktree/` в корне репозитория, игнорируется git. Основную
копию не меняйте: в ней не переключают ветки и не коммитят.

```sh
bin/worktree-start <N>    # создать или продолжить .worktree/issue-<N>, ветка issue/<N>
bin/worktree-finish <N>   # после merge в main: удалить worktree и локальную ветку
git worktree list
```

`bin/worktree-finish` запускайте из основной копии. Его отказ не обходите
через `--force`. Встроенные worktree агентов (`claude --worktree`,
`EnterWorktree`) не используйте.

## Проверки

```sh
go vet ./...
go test -race ./...
python3 scripts/test_distribution.py
python3 scripts/test_jtbd.py
git diff --check
```

Каталог `runs/` в каждом worktree свой и сначала пуст. Снимок Hexlet для
поиска готовит `python3 scripts/prepare_search.py runs/hexlet`.
