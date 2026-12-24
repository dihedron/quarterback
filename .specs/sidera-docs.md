# sidera: release documents

**Status:** approved 2026-12-24 (the answers to §8). Requirement: `AGENTS.md` rule 12, plan M10, backlog B-30. Requested on 2026-12-24: the Aldine ("aldus") theme, made into a theme of sidera's own in its navy, with the one-colour sidera logo, and a document for each module of the library.

## 1. The documents

**sidera**, attached to every release:

| Document | For | Answers |
| :--- | :--- | :--- |
| Setup Guide | whoever installs it | What a release holds, checking a release (checksums, signature), installing on Linux, macOS and Windows (archive, `.deb`, `.rpm`, `.apk`), shell completion, the first project (`sidera.yaml`, `fleet.star`, a first course), installing plugins, upgrading and removing |
| Operator's Guide | whoever runs courses | Projects and their files, the fleet (files, sources, selection, `fleet show`), courses (`apply`, `simulate`, `preflight`, `test`), secrets, SSH (keys, host keys, jump hosts, become), leases, timeouts and budgets, events and output, the logbook, modules from Git, exit codes, errors and troubleshooting; the reference of commands, settings and environment |
| Language Reference | whoever writes courses | The Starlark dialect, `main` and `PARAMS`, operations and their results, `spawn`, `join` and `attempt`, Unknown and `is_known`, `load` and modules, builtins, mocks and asserts; the reference of every operation of `std` (generated) |
| Plugin Developer's Guide | whoever writes a plugin | The model (the engine owns SSH; the Executor callback), the SDK (`pkg/sdk`), operations, check and apply, `known_after_apply`, `project_file`, secrets, fleet sources (with `unreachable`), the manifest and `sidera.lock`, testing with `sdktest`, releasing and signing |
| Architecture and Design Guide | whoever reads the code | The packages, a run from command line to logbook, the scheduler and the durability interface, the runtime, remote execution and `srlib`, the plugin protocol, the threat model |

**sidera-lxd-plugin** (B-30), attached to every release: its Setup Guide, Operator's Guide (every operation, the fleet source, remote LXD) and Architecture and Design Guide.

**sidera-module-library**: one guide per module (`cis/ubuntu-24.04`, `cis/rocky-9`, `iam`, `openbao`, `patroni`, and every later one), attached to the library's releases: what it does, what it needs on the fleet, its settings, its functions, a worked course, its tests, and its limits. A new module is not done without its guide.

Every document stands alone: a reader never needs `.specs/`, which stays the developers' design. Out of scope: an HTML site, translations, the Go API beyond its packages.

## 2. Toolchain

- AsciiDoc, set as tagged PDF (PDF/UA-1) by [aldvs](https://github.com/dihedron/aldvs) at a pinned version (v0.21.0 today), installed with `go install` into `build/tools` by `docs/build.sh`, as raphael does: Go is the only requirement, no docker, no LaTeX. Mermaid diagrams are `[mermaid]` blocks. Tables and diagrams too wide for a portrait page go in landscape sections (rule 12).
- One master per document (`docs/setup-guide.adoc`...), one file per chapter (`docs/<document>/NN-name.adoc`), shared parts in `docs/common/`.
- Rule 12 said "from Markdown sources"; aldvs reads AsciiDoc, so rule 12 reads "from AsciiDoc (or Markdown) sources" in the three repositories.

## 3. Look

- A theme of its own, **`sidera`**, derived from the Aldine theme of the aldvs manual (`docs/manual/theme` in aldvs), as raphael has it: A4 pages, 25 mm side margins, 11pt Cardo (SIL OFL 1.1, with its licence and `SHA256SUMS`, checked by the pack), black ink, and **sidera's navy, `#141B3C`, wherever the Aldine theme has its rubric red** (marks, initials, rules of headings, links).
- The theme is one pack in [aldvs-themes](https://github.com/dihedron/aldvs-themes), `sidera-X.Y.Z.zip`, listed in its `themes.json`. The three repositories fetch it with `--theme-dir https://…`, pinned to a version and its SHA-256.
- The logo is `assets/logo/sidera-mono.svg` in that navy alone, on a transparent background: `docs/common/artwork/logo.png` (900 px wide), in the pack. It is on the title page and in the middle of the running head. The page number is at the outer edge; the document's title, version and date are on the title page and in the running foot.

## 4. Kept complete

`docs/docs_test.go` fails when a generated reference is stale, or when a document misses something a user can meet. `go test ./docs -update` rewrites the generated parts.

- **sidera:** the reference of `std` operations (name, arguments with types and defaults, outputs, idempotence, timeouts), generated from the registry. Every command and flag (from go-flags), every `sidera.yaml` setting, every exit code, error kind and environment variable must be named.
- **LXD plugin:** the reference of its operations, generated from its manifest. Every `sources.lxd` setting and every `user.sidera.*` key must be named.
- **Library:** every public function of a module's `.star` files and every field of its settings must be named in the module's guide.

## 5. Build and publication

- `make docs` builds the PDFs into `build/docs/` (goreleaser cleans `dist/`). `make release` builds them with the release tag first. goreleaser attaches them to the release and lists them in the signed `checksums.txt`. A `docs.yml` workflow builds them on every change to `docs/` and attaches them to the run.
- The plugin does the same, with its own `docs/` and the same theme.
- The library gets releases: a tag `vX.Y.Z` builds the module guides and attaches them with a `checksums.txt`. Its first tag is `v0.1.0`, which is also what `@git//…@v0.1.0` labels in the guides and READMEs need.
- The documentation goes through the work in this order. Each step ends in a PR.
  1. The `sidera` theme pack in aldvs-themes, the build, and the Setup Guide.
  2. The Operator's Guide.
  3. The Language Reference.
  4. The Plugin Developer's Guide.
  5. The Architecture and Design Guide.
  6. The plugin's three guides.
  7. The library's guides and its first release.

## 6. Threat notes

- The build runs aldvs, installed by `go install` at a pinned version: the Go checksum database vouches for it. The fonts are checked by `SHA256SUMS`. A theme fetched over HTTPS is checked by SHA-256 too.
- Examples in the guides use placeholders (`example.org`, `203.0.113.0/24`, `secret("env:DB_PASSWORD")`), never real hosts, addresses, keys or tokens. `make secrets` covers `docs/`.
- The guides describe the security model as it is. The threat model of the Architecture and Design Guide comes from the specs, and is checked against the code at each release.

## 7. Acceptance

- `make docs` in each repository builds tagged PDFs (PDF/UA-1), which pass veraPDF as aldvs checks them, with the `sidera` theme and the navy logo.
- `go test ./docs` passes, and fails when an operation, command, setting or module function is added without documentation.
- The releases of sidera (next minor) and of the plugin attach their guides in the signed checksums; the library's `v0.1.0` attaches the module guides.
- `make secrets` passes over `docs/`.

## 8. Decisions

Answered on 2026-12-24:

1. AsciiDoc, and rule 12 reworded to "from AsciiDoc (or Markdown) sources".
2. One pack in aldvs-themes, fetched over HTTPS and pinned by SHA-256.
3. Library releases from `v0.1.0`, with the module guides attached.
4. The logo in navy alone, and a theme named `sidera`, derived from the Aldine one, with that navy instead of the rubric red.
