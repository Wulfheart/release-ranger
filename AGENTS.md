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
- Run `go test ./...` before opening a pull request. Use `--dry-run` for
  manual version previews. Use disposable local repositories for tests that
  create or push tags.
