# Releasing

`pipestep` uses the same release stack as `pf`: [semantic-release](https://semantic-release.gitbook.io/)
driven by conventional commits, automated through GitHub Actions — plus a
two-branch model: `dev` integrates daily work and publishes pre-releases, and
a `dev` → `main` merge is the release gate that publishes a stable version.

## Branch model

| Branch | Role | What publishing produces |
|---|---|---|
| `dev` | Integration — feature PRs target it | **Pre-releases**: `v0.3.0-dev.1`, `v0.3.0-dev.2`, … |
| `main` | Stable — default branch; receives `dev` → `main` PRs | **Stable releases**: `v0.3.0` + GitHub Release |

Daily flow:

1. Cut feature branches from `dev`; PR them back into `dev` (CI must pass).
2. Merging to `dev` publishes a pre-release automatically, if the commits
   warrant one.
3. When ready to ship: open a `dev` → `main` PR, review, merge → the stable
   release is published.

`main` therefore always reflects exactly what was last released. There are no
bot commits on either branch (semantic-release only creates tags and GitHub
Releases), so the branches never drift in conflict-prone ways.

## What every published version contains

- A git tag (`v0.3.0`, or `v0.3.0-dev.4` for dev pre-releases) — the version
  string `go get` resolves.
- A **GitHub Release** with auto-generated notes: changelog sections
  (`### Features`, `### Bug Fixes`, …) built from the conventional commits,
  with breaking changes highlighted, plus the `go get` line appended by the
  `releaseBodyTemplate`. Pre-releases are marked as pre-releases on the
  Releases page.
- **Source code archives** (`Source code (zip)` / `Source code (tar.gz)`) —
  generated automatically by GitHub from the tag. `pipestep` is a library: no
  binary builds, no GoReleaser.
- pkg.go.dev indexes the tag automatically.

**The GitHub Releases page is the changelog.** `pipestep` deliberately keeps no
in-repo `CHANGELOG.md`: a bot-maintained changelog file would conflict on every
`dev` → `main` merge in the two-branch model (this is why `pf` ships without
one either).

## Using pre-releases

Pre-releases are valid Go module versions and strictly opt-in:

```bash
go get github.com/pipestep/pipestep@v0.3.0-dev.4   # pin a specific dev pre-release
go get github.com/pipestep/pipestep@dev            # or track the dev branch head
go get github.com/pipestep/pipestep@latest         # latest stable — never a pre-release
```

## Commit conventions

Format (Conventional Commits 1.0.0):

```text
<type>(<optional scope>)!<optional space>: <description>
```

Examples: `feat: add per-step timeouts`,
`fix(controller): drop events after the run loop exits`,
`docs: document Handle.Events`.

CI validates **pull request titles** and **every commit pushed to `main` or
`dev`** (`scripts/check-commits.sh`). Git-generated `Merge …` / `Revert …`
messages are exempt. Note: semantic-release itself would silently *ignore*
non-conforming commits — the CI check exists so a malformed message can never
quietly miss a release.

Optional authoring aid: Commitizen — `npm install` once, then `npm run commit`
(or `npx cz`). Config lives in `package.json`.

### How types map to versions

The house ruleset (`.releaserc`, identical to `pf`) applies to both lanes; on
`dev` the computed version simply gets the `-dev.N` pre-release suffix:

| Type / marker | Release |
|---|---|
| `feat` | minor (`0.0.1` → `0.1.0`) |
| `fix`, `perf`, `revert`, `refactor`, `build`, `docs` | patch (`0.1.0` → `0.1.1`) |
| `feat!` / `fix!` or a `BREAKING CHANGE: …` footer | **major** |
| `style`, `test`, `chore`, `ci` | no release |

Two consequences worth internalizing:

- **`docs:` and `refactor:` commits cut a release.** That is the intentional
  house rule — keep docs-only changes meaningful, or batch them.
- **Pre-1.0, `major` still means major**: a breaking change on `0.x` releases
  `1.0.0` (verified against `pf`'s tag history: `v0.2.0` → `v1.0.0-dev.*`).
  There is no "bump minor instead pre-1.0" behavior — plan breaking releases
  accordingly.

### Breaking changes

Mark them with `!` after the type/scope and/or a footer — `cz` prompts for
both:

```text
feat!: redesign the Key API

BREAKING CHANGE: Key.From now returns (T, bool) instead of (T, error).
```

### Forcing a specific version

semantic-release has no `Release-As` footer. The manual escape hatch is to cut
the release yourself:

```bash
git tag v0.3.0 && git push origin v0.3.0
gh release create v0.3.0 --notes "..."
```

The next semantic-release run sees `v0.3.0` as the last release and continues
from there.

## Go module versioning

- The module path is `github.com/pipestep/pipestep` (no `/vN` suffix), valid through
  **v1.x**. Tags must be `vX.Y.Z` for the Go checksum database and pkg.go.dev.
- **v2.0.0 is a breaking structural change**: the module path must become
  `github.com/pipestep/pipestep/v2` (go.mod plus every import). Plan it as a
  deliberate migration, not a routine release.
- The `"version": "local"` field in `package.json` is intentional: this repo is
  not an npm package. **Git tags are the single source of truth for versions.**

## Node tooling (why a package.json in a Go repo?)

`package.json` + `package-lock.json` exist solely for the release/commit
toolchain (semantic-release, commitizen). CI runs `npm ci` and
`npx semantic-release`. Nothing is published to npm and the Go module is
unaffected. Node version is pinned in `.nvmrc` (24).

## First release (bootstrap)

`v0.0.1` predates this automation and is tagged manually — a one-time step
after the GitHub repo exists:

```bash
# 0. Create the org + repo FIRST, in the browser signed into your PERSONAL
#    github.com account: organization "pipestep" (Free plan), then a public
#    repo named "pipestep" WITHOUT initializing README/.gitignore/license.
#    (gh cannot create orgs; if you've run
#    `gh auth login --hostname github.com` with your personal account,
#    `gh repo create pipestep/pipestep --public --source=. --remote=origin`
#    also works and adds the remote below.)

# 1. Point git at it (skip if `gh repo create --remote` already did):
git remote add origin https://github.com/pipestep/pipestep.git

# 2. Mark the initial release point:
git tag v0.0.1

# 3. Push the tag BEFORE the branches, so the first semantic-release runs see
#    v0.0.1 as the last release (otherwise they analyze the whole
#    pre-convention history):
git push origin v0.0.1
git push -u origin main
git branch dev                # dev starts at the same commit as main
git push origin dev

# 4. Optional: publish the GitHub Release page for v0.0.1
gh release create v0.0.1 --title "v0.0.1" --notes "Initial public release."
```

The `0.0.x` start is deliberate: per semver, everything in `0.y.z` is
unstable, and the first `feat:` merge naturally promotes the project to
`0.1.0` once the API has taken shape.

The first automatic pre-release then happens on the next merge to `dev` that
contains a releasable commit.

## Recommended branch protection

On **both** `main` and `dev`:

- Require status checks to pass: **Test** and **Conventional commits**
- Require branches to be up to date before merging

On `main`, additionally:

- Require a pull request before merging (the `dev` → `main` PR *is* the
  release gate)
- Do not allow force pushes

No push restrictions are needed for the release bots: without an in-repo
changelog, semantic-release only pushes tags. The workflows' `permissions:`
blocks (`contents`, `issues`, `pull-requests` write) are all they need — no
extra secrets or tokens.

## FAQ

- **Where is the changelog?** The [Releases page](https://github.com/pipestep/pipestep/releases)
  — every version has generated notes there. There is deliberately no in-repo
  `CHANGELOG.md`.
- **Why did a merge to `dev` publish something?** The house rules: `feat` →
  minor; `fix`/`perf`/`revert`/`refactor`/`build`/`docs` → patch; `style`/
  `test`/`chore`/`ci` publish nothing. On `dev` these become `-dev.N`
  pre-releases.
- **Why did a docs-only change publish a release?** Same house rule as `pf` —
  intentional.
- **The workflow said "No release scheduled"?** Correct behavior: none of the
  pushed commits warrant a version bump.
- **Can I force an exact version?** Yes — the manual tag + `gh release create`
  escape hatch above; semantic-release continues from the newest tag.