# Contributing

## Setup

1. Install Go, a C compiler (required for CGO via `github.com/smacker/go-tree-sitter`), and [Task](https://taskfile.dev/).
2. Run `task doctor` to inspect active Go and pinned repository tools.
3. Run `task hooks:install` to install the Lefthook Git hooks.

## Before opening a change

1. Keep `internal/` package boundaries acyclic as documented in [`ARCHITECTURE.md`](ARCHITECTURE.md); keep CGO isolated in `internal/parser`.
2. Keep tool versions pinned in `Taskfile.yml` (not duplicated in hooks or CI).
3. Run `task ci` (and `task vulncheck` when online) before opening a pull request.
   - `task vet:cross` runs Windows CGO `go vet` via `x86_64-w64-mingw32-gcc` when available on Linux/macOS (and natively on Windows); Linux CI installs `gcc-mingw-w64-x86-64` so cross-vet always executes.
   - When Python 3 and Pydantic v2 are available, also run `task test:integration`.
4. Keep `Taskfile.yml` commands cross-platform across Linux, macOS, and Windows.
5. Follow Conventional Commits without `!` or `BREAKING CHANGE` footers on the `v1` module path.

## Git hooks

`task hooks:install` enables Lefthook across five lifecycle stages:

- `pre-commit` (parallel): conflict/whitespace check, >1 MiB staged file guard, `gitleaks` staged secret scan, `.editorconfig` check, staged Go formatting, `go vet`, all linters (`task lint`), `go.mod` check, `.golangci.yml` / `lefthook.yml` schema validation, and `actionlint` / `pinact` workflow checks.
- `commit-msg`: Conventional Commits format check (for example, `feat: add parser test` or `fix(cli): cancel conversion`).
- `pre-push` (parallel): full local CI gate (`build`, `fmt:check`, `vet`, `vet:cross`, `lint`, `mod:check`, `hooks:check`, `editorconfig:check`, `actions:lint`, `actions:pin:check`, `secrets:check`, `test:race`).
- `post-merge` / `post-checkout`: runs `go mod download` whenever `go.mod` or `go.sum` changes. A new worktree skips it, and Go downloads modules on demand.

`git commit` is refused while `task lint` finds something. The check runs when a
Go file, `go.mod`, `go.sum` or `.golangci.yml` is staged. It reads the whole
working tree, so unfinished work that you did not stage can also stop a commit.
Put that work aside with `git stash push --keep-index --include-untracked`,
commit, then run `git stash pop`. Merge commits and rebases skip `pre-commit`,
and `pre-push` checks them.
