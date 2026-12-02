# Working on v2

- Build the diff page before any Go command: `(cd web && npm ci && npm run build)`. The binary embeds `cmd/v2/dist`, so `go build`, `go vet` and the tests fail without it.
- Run `scripts/check.sh` before you commit. It runs every linter and formatter that CI runs.
- Tests are end to end only. Each one in `e2e/` drives the built `v2` binary in a temp folder. Don't add unit tests.
- Run `go test ./...` after any change. `scripts/coverage.sh` lists the code no test runs; new code should not show up there. A change to what v2 writes also needs a check that a release binary still reads it, and that it reads what a release binary wrote.
- `cmd/v2/agents_section.md` is what `v2 init` puts in a user's project. It isn't for working on this repo.
- Write the reason behind a design choice in `docs/decisions.md`.

## Rules and what enforces them

When a mistake repeats, fix it with a check, then add its row here. A rule with nothing enforcing it is a judgment call.

| Rule | Enforced by |
|---|---|
| Build the page before Go commands | `go build` fails: the binary embeds `cmd/v2/dist` |
| Run `scripts/check.sh` before you commit | CI runs the same checks; `ci-ok` blocks the merge |
| Tests live in `e2e/` and drive the built binary, never its packages | `depguard` in `.golangci.yml` |
| Tests pass on macOS, Linux, Fedora and git 2.25 | CI jobs `macos`, `linux`, `fedora`, `old-git` |
| A release binary reads what this build writes, and the reverse | the `OLD_RELEASE` test in CI |
| Code is formatted | `golangci-lint fmt` in `scripts/check.sh`, `golangci-lint run` in CI |
| Name no service behind the site, deployment, internal note or tool that wrote a change | `scripts/public-words.sh`; a line that must keep one says `public-ok(date): reason` |
| Write design reasons in `docs/decisions.md` | Nothing; a judgment call |
