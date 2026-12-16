# Contributing to pipestep

Thanks for investing time in improving the project! Our goal is to make `pipestep` a welcoming home for anyone building terminal-first workflows. The notes below explain how to set up your environment, propose changes, and collaborate effectively.

## Before you start

- **Talk early.** Open an issue or start a draft PR as soon as you have an idea. A quick chat about the UX usually saves time later.
- **Look around.** Check open issues and pull requests to make sure we are not already working on the same feature.
- **Respectful collaboration.** We expect everyone to approach discussions with empathy and kindness. Treat others the way you would like to be treated.

## Development setup

1. Install the latest Go toolchain (>= 1.25 – see `go.mod` for the canonical version).
2. Fork and clone the repository:
   ```bash
   git clone https://github.com/<your-gh-handle>/pipestep.git
   cd pipestep
   ```
3. Install dependencies (Go modules handles this automatically the first time you build or test).

### Running the test suite

Run all tests before opening a pull request:

```bash
go test ./...
```

Add unit tests or example programs whenever you change behavior. The `steps_test.go` file is a good reference for pipeline validation examples.

### Formatting and linting

- Format Go files with `gofmt` (the Go tooling and many editors do this automatically on save).
- Keep imports tidy using `goimports` or your editor’s equivalent.
- Prefer descriptive variable names and short helper functions over large blocks of inline logic.

### Trying the examples

Experiment with the end-to-end demos to validate your UX changes:

```bash
go run ./examples/pipeline
go run ./examples/console
go run ./examples/cobra
```

## Commit conventions

We use [Conventional Commits](https://www.conventionalcommits.org/) — they drive semantic versioning and the generated changelog (full release flow in [docs/RELEASING.md](docs/RELEASING.md)):

```text
<type>(<optional scope>)!: <description>
```

- Types: `feat`, `fix`, `perf`, `revert`, `build`, `chore`, `ci`, `docs`, `refactor`, `style`, `test`.
- `feat` ships as a minor release, `fix` as a patch; a `!` after the type/scope or a `BREAKING CHANGE: …` footer marks a breaking change.
- CI enforces the convention on pull request titles and every commit pushed to `main` or `dev`.

Examples:

```text
feat: add per-step timeouts
fix(controller): drop events after the run loop exits
docs: document Handle.Events
feat!: redesign the Key API
```

### Optional: Commitizen

`cz` walks you through writing a conforming message interactively — type, scope, description, and the `BREAKING CHANGE` footer:

```bash
npm install            # once, in the repo root (installs the release/commit tooling)
npm run commit         # or: npx cz
```

The configuration lives in `package.json` (this is still a Go module — the npm tooling is used only for `cz` and releases; nothing is published to npm). Commitizen is an authoring aid; CI remains the enforcer, so messages stay conventional even without it.

## Opening a pull request

- Title your PR with a conventional-commit subject (e.g. `feat: …`) — CI checks it, and it feeds the generated release notes.
- Target `dev` for day-to-day changes; `main` only receives `dev` → `main` release PRs (see [docs/RELEASING.md](docs/RELEASING.md)).
- Keep pull requests focused. Multiple small PRs are easier to review than a giant one.
- Describe the problem, the approach you chose, and any alternatives you considered.
- Include screenshots or GIFs for TUI changes so reviewers can understand the impact quickly.
- Reference related issues (e.g. “Fixes #123”) to automatically close them when merged.
- Mark the PR as “Draft” if you are still iterating and want early feedback.

## Documentation improvements

Docs, examples, and tutorial updates are hugely valuable. If you see something confusing, unclear, or missing, please open an issue or PR—even small wording fixes help newcomers ramp up quickly.

## Reporting bugs or requesting features

When filing an issue:

- State the command, environment, and Go version you are using.
- Share an outline of the pipeline or question setup that reproduces the behavior.
- Attach screenshots or logs when possible. Redact secrets before posting.

Feature requests are easier to prioritize when you describe the workflow you are automating and why `pipestep` is a good fit.

## Thank you

We appreciate every contribution—from spelling fixes to ambitious features. Thank you!
