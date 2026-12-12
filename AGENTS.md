# Contributor guidelines

- Write all repository content in English, including documentation, comments,
  user-facing strings, branch names, commit messages and pull requests.
- Keep the primary checkout on `main` and up to date with `origin/main`.
  Run `git fetch origin` and `git merge --ff-only origin/main` there before
  starting work and after a pull request merges. Preserve local changes and
  report divergence instead of resetting the checkout.
- Always work in a separate Git worktree for each contribution. For example,
  run `git worktree add -b docs/usage ../rer-usage origin/main` from the
  primary checkout, then edit, test and commit in `../rer-usage`.
- Run `go test ./...` and `scripts/coverage.sh` before opening a pull
  request. Every package must keep 100% statement coverage. The `test`
  workflow checks both on each pull request. On macOS run the coverage
  script with Go 1.23 or later. Use `--dry-run` for manual version
  previews. Use disposable local repositories for tests that create or
  push tags.
