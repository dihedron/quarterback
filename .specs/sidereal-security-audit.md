# Sidereal Security & Quality Audit

- **Date:** 2026-12-20
- **Commit:** `e911859` (`docs/backlog-crlf`)
- **Scope:** Generated and embedded POSIX/bash scripts (`internal/remote/script.go`, `internal/remote/sh/*.sh`, `internal/std/sh/*.sh`, `internal/command/completion.go`, `showcases/**/*.sh`, `packaging/postinstall.sh`, `test/lab/lab.sh`, `test/bench/run.sh`) and core Go codebase (`cmd/sidereal`, `internal/*`, `pkg/*`).

## Remediation status

The findings, proposed fixes and verdict below describe the original commit. Use the [remediation record](sidereal-security-audit-review.md#remediation-record) for implementation choices, regression tests and operating limits. The review rejected the crash claim in finding 12. The other findings received code or test changes.

The follow-up for 1, 2, 5 and 17 adds private upload staging, parent directory checks for root, snapshot redaction at run exit and HTTPS-only redirects for target HTTPS downloads. Operators should run shared-tree operations as the directory owner and install curl for target HTTPS downloads.

## Original summary

**What this repo does:** Sidereal is an agentless configuration and automation engine in Go that runs Starlark plays from a controller over SSH, sending POSIX shell scriptlets to Linux targets with no agent installed. It manages host leases, privilege escalation (`sudo`/`doas`), secret redaction, run records, and hash-pinned gRPC plugins.

**Assumed load:** One operator or CI job managing tens to hundreds of hosts concurrently (`forks = 50` default), including multi-user target servers where non-root local users are untrusted.

---

## Must fix

### 1. Symlink overwrite as root and world-readable temp tar in `file.unpack`
- **Location:** `internal/std/sh/file_unpack.sh:L21`, `internal/std/file.go:L674-678`
- **What this is:** `file.unpack` uploads an archive to the destination directory (`0600`), then runs `file_unpack.sh` in a second SSH session to decompress and extract it.
- **Problem:** Line 21 writes `$tool <"$archive" >"$archive.tar"` with a predictable name and default `umask 022` instead of `sr_mktemp`. A local service user who owns the destination directory (such as `/var/www` or `/opt/app`) sees `.sr.<rand>` land and creates a symlink `.sr.<rand>.tar -> /etc/shadow`; Linux `fs.protected_symlinks` allows following symlinks owned by the directory owner, so root overwrites `/etc/shadow`. Even without an attacker, `$archive.tar` is world-readable (`0644`) during extraction.
- **Fix:** Create the intermediate tar file with `tarfile=$(sr_mktemp)` (mode `0600`, exclusive create) inside a `0700` temp directory owned by the running user, or stream decompression directly into `tar` after verifying integrity.
- **If we skip it:** Any compromised non-root service account can escalate to root whenever a play unpacks an archive into its directory with `_become = True`, and private archive contents leak to local users while unpacking.

### 2. Symlink following on `chown`/`chmod` lets non-root users take over arbitrary files
- **Location:** `internal/std/sh/file_set.sh:L7-27`, `internal/remote/sh/put_check.sh:L3-7`
- **What this is:** `file_set.sh` applies owner and mode changes for `file.attrs`, `file.copy`, `file.content`, and `file.directory`; `put_check.sh` updates permissions when a file's checksum already matches.
- **Problem:** `file_stat.sh` checks whether the path is a symlink in one SSH session, then `file_set.sh` runs `chown --` and `chmod --` in a separate session with no symlink check (and `[ ! -d "$path" ]` follows symlinks too). In `put_check.sh`, there is a time-of-check to time-of-use (TOCTOU) gap while hashing. A non-root user who owns the parent directory can swap the path for a symlink to `/etc/shadow` so root gives them ownership of it.
- **Fix:** Check `[ ! -L "$path" ]` immediately before `chown`/`chmod` in `file_set.sh` and `put_check.sh`, use `chown -h` where supported, and never run `chown`/`chmod` through symlinks.
- **If we skip it:** A non-root user with write access to a managed directory can trick a `_become = True` play into giving them ownership or write permissions on `/etc/shadow` or `/etc/sudoers`.

### 3. Data race in `Redactor` under parallel runs can crash or miss masking secrets
- **Location:** `internal/redact/redact.go:L59-60`, `internal/redact/redact.go:L101-105`
- **What this is:** `Redactor` masks every resolved secret across concurrent event writers while parallel host tasks resolve new secrets.
- **Problem:** `snapshot()` returns the `r.values` slice header without copying and releases the read lock, then `scan()` iterates that backing array unlocked. When another goroutine calls `Add()`, `append` and `slices.SortStableFunc` reorder the same backing array in place — an unsynchronized data race on `[]string`.
- **Fix:** Copy-on-write in `Add()`: `next := append(slices.Clone(r.values), value); slices.SortStableFunc(next, ...); r.values = next`. Reads stay lock-free after `snapshot()` with zero extra allocations.
- **If we skip it:** Concurrent `parallel()` runs that resolve secrets while emitting events can crash with a torn string header read or silently emit an unmasked secret.

### 4. Protocol nonce leaks in `ps` when `become_password` is used
- **Location:** `internal/remote/script.go:L122-128`, `internal/remote/script.go:L154-157`
- **What this is:** `assemble()` adds a random nonce (`SR_NONCE`) to every scriptlet so command stdout cannot spoof `@@SR:<nonce>` protocol records to the controller.
- **Problem:** When a host uses `become_password`, `assemble()` embeds that exact `nonce` in the command line passed to `sudo ... -- /bin/sh -c 'while ... [ "$l" = <nonce> ] ...'`. Because `sudo` stays alive as parent process for the whole run, any local user or child process on the target can read `/proc/<sudo_pid>/cmdline`, grab `nonce`, and print forged `@@SR:<nonce>` records (`out`, `changed`, `fail`) to stdout.
- **Fix:** Generate a separate random string (`marker := strings.ToLower(rand.Text())`) for the password-sync loop in `boot`, never putting `SR_NONCE` in `a.command`.
- **If we skip it:** Any local user or unprivileged command run under `_become` with a password can defeat the nonce framing guarantee and spoof operation results to the controller.

### 5. Run record snapshots write secrets in plain text to disk
- **Location:** `internal/command/play/play.go:L280-291`
- **What this is:** At run start, `snapshot()` saves `params.json`, `inventory.json`, and `plugins.json` into `.sidereal/runs/<run_id>/`.
- **Problem:** `event.Bus` masks sensitive keys (`*password*`, `*token*`, `*secret*`, `*_key`) and resolved secret values in `events.jsonl`, but `snapshot()` calls `json.MarshalIndent` directly and never invokes `red`. Any `-p api_token=...` parameter or host variable named `db_password` (or echoing a resolved plugin secret) is stored unredacted on disk.
- **Fix:** Pass `snapshot()` the `*redact.Redactor` and clean/redact `params` and `inv.Describe()` before writing `params.json` and `inventory.json`.
- **If we skip it:** Secrets masked in terminal output and `events.jsonl` silently persist in plain text inside `.sidereal/runs/`.

### 6. `inventory show` resolves plugin secrets without a redactor
- **Location:** `internal/command/inventory/inventory.go:L98-106`
- **What this is:** `sidereal inventory show -i plugin:NAME` starts inventory plugins and resolves their configured secrets.
- **Problem:** `list()` passes `secret.Resolver{Root: root}.Resolve` straight to `plugin.Open` without registering resolved values in a `redact.Redactor`. If plugin setup or `List` fails and includes a credential in its error or stderr, `cmd/sidereal/main.go:L37` prints the raw secret to stderr.
- **Fix:** Create a `redact.Redactor` in `list()`, add every resolved secret to it, and wrap any returned error with `red.String(err.Error())`.
- **If we skip it:** A failing inventory plugin dumps API tokens or passwords into CI logs and terminal output.

### 7. `elevate()` puts untrusted target `$PATH` ahead of safe system directories
- **Location:** `internal/remote/script.go:L157`
- **What this is:** When `_become` is set, `elevate()` wraps the command in `/bin/sh -c 'PATH=$PATH:...; export PATH; exec sudo ...'`.
- **Problem:** Putting `$PATH` before the fixed safe `path` lets a writable directory earlier in the login user's `$PATH` (such as `~/bin` or `.`) shadow `sudo` or `doas`. When `become_password` is configured, Sidereal pipes the sudo password straight into that shadowed binary's stdin — contradicting line 92, which overwrites `PATH` cleanly for scriptlets.
- **Fix:** Put the fixed `path` first (`PATH=` + path + `:$PATH`, or `PATH=` + path alone), and inject the binary path in `TestBecome` via a test-only field on `Target` instead of `PATH`.
- **If we skip it:** A trojan `sudo` in a login user's `~/bin` or `.` silently captures `become_password` on first connection.

### 8. `file.download` with `via = "target"` does not validate the URL scheme
- **Location:** `internal/std/http.go:L145-193`, `internal/remote/sh/srlib.sh:L165-175`
- **What this is:** `file.download` fetches a URL either on the controller (`via = "controller"`) or directly on the target host (`via = "target"`).
- **Problem:** `via = "controller"` calls `open()`, which enforces `http://` or `https://`. `via = "target"` skips `open()` and passes `in.URL` straight to `curl -fsSL -o "$2" -- "$1"`, which accepts `file:///etc/shadow`, `gopher://`, `ftp://`, or `scp://` and expands URL globbing (`{...}`, `[...]`).
- **Fix:** Validate `u.Scheme == "http" || u.Scheme == "https"` and `u.Host != ""` at the start of `fileDownload`, and add `-g --proto =http,https --proto-redir =http,https` to `curl` in `sr_fetch`.
- **If we skip it:** Untrusted or parameterized URLs passed to `file.download(..., via = "target")` can read arbitrary local files on the target or speak non-HTTP protocols.

### 9. `file.tempdir` check allows `..` traversal into `rm -rf` at run end
- **Location:** `internal/std/file.go:L616-622`
- **What this is:** `file.tempdir` creates a temporary directory on the target and registers an `AtEnd` scriptlet to delete it with `rm -rf`.
- **Problem:** Line 617 only checks `strings.HasPrefix(dir, "/tmp/.sr.")`. A hostile target or broken `mktemp` returning `/tmp/.sr.abc/../../etc` passes this check and schedules `rm -rf -- /tmp/.sr.abc/../../etc` as the operation's `_become` user when the run finishes.
- **Fix:** Reject any `dir` containing `/` or `..` after `/tmp/.sr.`, requiring `path.Clean(dir) == dir && path.Dir(dir) == "/tmp" && strings.HasPrefix(path.Base(dir), ".sr.")`.
- **If we skip it:** A compromised target can turn `file.tempdir`'s cleanup hook into an arbitrary `rm -rf` as root.

### 10. `file.unpack` skips `absolute(in.Dest)`, enabling `unzip` flag injection
- **Location:** `internal/std/file.go:L643-678`, `internal/std/sh/file_unpack.sh:L8`
- **What this is:** `file.unpack` copies an archive into `dest` and extracts it with `unzip` or `tar`.
- **Problem:** Unlike every other `file.*` operation, `fileUnpack` checks `absolute(in.Creates)` but never calls `absolute(in.Dest)`. If `dest` is a relative path starting with `-` (such as `-x`), `archive` becomes `-x/.sr.<rand>`, and `unzip -q -o "$archive" -d "$dest"` has no `--`, so `unzip` parses `$archive` as CLI flags.
- **Fix:** Add `if err := absolute(in.Dest); err != nil { return p, nil, err }` at the start of `fileUnpack`.
- **If we skip it:** Relative `dest` paths behave inconsistently with all other `file.*` operations and break or inject flags into `unzip`.

### 11. Caller `env` overrides `LC_ALL` and `IFS` before `srlib`, breaking record framing
- **Location:** `internal/remote/script.go:L92-99`, `internal/remote/sh/srlib.sh:L13`
- **What this is:** `assemble()` sets `LC_ALL=C` so `${#3}` in `sr__rec` measures bytes, not characters, as required by the framing parser.
- **Problem:** User `r.env` exports are emitted right after line 92 and before `srlib`. Passing `env = {"LC_ALL": "C.UTF-8"}` with `interpreter = "bash"` makes `${#3}` count characters, so any non-ASCII `sr_log`/`sr_emit` value (e.g. `"café"`, 4 chars / 5 bytes) aborts the run with `broken result record`. Passing `env = {"IFS": "/"}` breaks word splitting inside `srlib`.
- **Fix:** Emit `r.env` exports only right before `r.text` (after `srlib` setup), reject `IFS` alongside `SR_NONCE`, and compute `${#3}` in `sr__rec` under `LC_ALL=C`.
- **If we skip it:** Plays setting a UTF-8 `LC_ALL` in `cmd.sh` crash with protocol errors whenever a scriptlet emits non-ASCII text.

---

## Should fix

### 12. `lease_release.sh` omits symlink, ownership, and numeric validation
- **Location:** `internal/remote/sh/lease_release.sh:L4-13`
- **What this is:** At run end, `lease_release.sh` moves and removes `/tmp/.sidereal-lease` if it still belongs to this run.
- **Problem:** Unlike `lease_take.sh`, it never checks `[ ! -L "$dir" ]`, `[ ! -L "$dir/holder" ]`, directory ownership, or that `expires` is numeric. A non-numeric `expires` in `holder` crashes `[ "$expires" -gt ... ]` under `set -eu`.
- **Fix:** Reuse the numeric `case` check from `lease_take.sh` and check `[ ! -L "$dir" ] && [ ! -L "$dir/holder" ] && [ "$(sr_stat "$dir" | cut -d ' ' -f 2)" = "$(id -u)" ]` before `mv`/`rm -rf`.
- **If we skip it:** Corrupt or tampered lease files cause spurious lease-release failures on cleanup.

### 13. `dd bs=1 count=N` runs two syscalls per byte on every `become_password` or `stdin` scriptlet
- **Location:** `internal/remote/script.go:L121`
- **What this is:** When a scriptlet takes stdin or a sudo password, `boot` reads the script text from stdin with `dd bs=1 count=<len>` so the shell does not read ahead into the script's stdin.
- **Problem:** Every `user.user`, `file_write`, `put`, and `become_password` call executes `2 * len(text)` syscalls (~16,000 syscalls for an 8 KB scriptlet; 33.5 million syscalls for a 16 MB `cmd.sh` file) across up to 50 concurrent forks.
- **Fix:** Use `head -c N` when available (standard on GNU/BusyBox/BSD) and fall back to `dd bs=1 count=N` only if `head -c` is missing.
- **If we skip it:** Large plays using `become_password` or `cmd.sh(src=...)` with stdin burn heavy CPU and latency on targets.

### 14. Generated bash/zsh/fish completion scripts mis-handle spaces and glob characters
- **Location:** `internal/command/completion.go:L136`, `internal/command/completion.go:L147-148`, `internal/command/completion.go:L175`
- **What this is:** `sidereal completion bash|zsh|fish` generates shell completion scripts.
- **Problem:** In bash, `COMPREPLY+=($(compgen -f -- "$cur"))` is unquoted, so filenames with spaces split across entries and filenames containing `*`/`?` expand against the current directory. In `shPath` (`L136`) and fish (`L175`), `$w` / `$c` sits unquoted on the pattern side of `[[ $known == *...* ]]` / `string match`, so typing `sidereal *` matches arbitrary subcommands.
- **Fix:** Populate `COMPREPLY` with `mapfile -t` (or `IFS=$'\n'` with `set -f`), and quote `$w` (`*"|${cmdpath:+$cmdpath }""$w""|"*`) or match literally in bash/zsh/fish.
- **If we skip it:** Tab-completion breaks in directories with spaces or wildcard characters in filenames.

### 15. Profile and log files are world-readable (`0644`), and `.env` startup logging is broken
- **Location:** `cmd/sidereal/init.go:L39-45`, `cmd/sidereal/init.go:L81`, `cmd/sidereal/init.go:L95`, `cmd/sidereal/init.go:L108`
- **What this is:** `cmd/sidereal/init.go` loads an optional `.env` file and opens debug log, CPU profile, and heap profile files from environment variables.
- **Problem:** `os.Create` uses mode `0666` masked by umask (`0644`), so memory profiles (which can hold in-memory secrets/keys) and log files are readable by other local users. Also, line 44 logs `"successfully loaded .env file"` even when `godotenv.Load` failed on line 41, and those `slog.Info` calls run before `slog.SetDefault`, printing noise even when logging is disabled.
- **Fix:** Open log and profile files with `os.OpenFile(..., os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)`, fix the `if/else`, and move `.env` loading after logger setup (or remove `godotenv` if not needed).
- **If we skip it:** Enabling profiling or file logging on a shared controller exposes heap/log data to other local users.

### 16. `--accept-new-hostkeys` pins keys even after a trusted CA explicitly rejected the certificate
- **Location:** `internal/remote/auth.go:L130-154`
- **What this is:** `hostKeys.verify()` checks SSH host certificates against `@cert-authority` lines in `known_hosts` and falls back to plain host keys when no CA matches.
- **Problem:** If a trusted CA matches the host and rejects the server's certificate as expired or for the wrong hostname, `verify()` still falls back to checking the raw `cert.Key` and — when `--accept-new-hostkeys` is active — silently pins the rejected server's key into `known_hosts`.
- **Fix:** In the `cert, ok := key.(*ssh.Certificate)` branch, return `&hostKeyError` immediately when `certErr` is not a `*knownhosts.KeyError` (meaning a trusted CA matched and rejected the cert).
- **If we skip it:** Operators using `--accept-new-hostkeys` to onboard new hosts can permanently bypass host-CA expiry and principal checks.

### 17. HTTP client allows `https://` to `http://` downgrade redirects
- **Location:** `internal/std/http.go:L81-92`
- **What this is:** `http.get`, `http.request`, and controller-side `file.download` follow up to 10 HTTP redirects.
- **Problem:** `CheckRedirect` strips `secret_headers` when the scheme changes, but still follows an `https://` -> `http://` redirect, exposing regular `headers` and the request path in cleartext and accepting unencrypted response bodies.
- **Fix:** Return an error in `CheckRedirect` when `via[0].URL.Scheme == "https" && next.URL.Scheme != "https"`.
- **If we skip it:** A misconfigured or hijacked endpoint can silently downgrade HTTPS API calls to plaintext HTTP.

### 18. Showcase script `setup_bootloader.sh` interpolates kernel arguments raw into `sed`
- **Location:** `showcases/cis-rocky-9/cis/setup_bootloader.sh:L17`
- **What this is:** The Rocky 9 CIS showcase appends kernel parameters to `/etc/default/grub`.
- **Problem:** `sed -i "s/^\(GRUB_CMDLINE_LINUX=\"[^\"]*\)\"/\1 $arg\"/"` uses `/` as delimiter and does not escape `$arg`. Any kernel argument with `/` (such as `console=/dev/ttyS0` or `root=/dev/mapper/...`) breaks `sed`, and `&` or `\` corrupts the boot line.
- **Fix:** Escape `\`, `&`, and the delimiter in `$arg`, or edit the line with `awk` using `ENVIRON`.
- **If we skip it:** Reusing the showcase script with device-path kernel flags fails or corrupts `/etc/default/grub`.

### 19. Missing concurrent test for `Redactor` and symlink tests for `file_set` / `file_unpack`
- **Location:** `internal/redact/redact_test.go`, `internal/std/std_test.go`
- **What this is:** Unit tests for secret redaction and core file operations.
- **Problem:** `redact_test.go` only calls `Add` and `String`/`Writer` sequentially, so `go test -race` never catches finding #3. `std_test.go` has no test where a symlink sits at the target path of `file_set` or at `$archive.tar` for `file_unpack`.
- **Fix:** Add a concurrent `Add` + `String` test in `redact_test.go` and symlink regression tests in `std_test.go`.
- **If we skip it:** Both bugs can reappear unnoticed in CI.

---

## Nice to have

### 20. `awk -v` expands backslash escapes in `service.sh` and `getent.sh`; `godotenv` is a single-site dependency
- **Location:** `internal/std/sh/service.sh:L6`, `internal/std/sh/getent.sh:L11-12`, `cmd/sidereal/init.go:L14,39-45`
- **What this is:** `service.sh` and `getent.sh` pass user inputs to `awk` via `-v`, and `cmd/sidereal/init.go` pulls in `github.com/joho/godotenv` solely for a 5-line optional `.env` loader.
- **Problem:** `awk -v` interprets `\x..` and `\n` escape sequences, breaking lookups for systemd unit names containing `\` (which `servicePattern` explicitly permits) or backslashes in `getent` keys. Meanwhile `godotenv` adds an external dependency for a feature that defaults to off (`DotEnvVarName` empty in dev builds).
- **Fix:** Pass values to `awk` via `k="$2" awk '... $1 == ENVIRON["k"] ...'`, and drop `godotenv` if `.env` loading is not required by operators.
- **If we skip it:** Escaped systemd unit names fail OpenRC/awk matching, and one unnecessary dependency remains in `go.mod`.

---

## Original verdict

Strong security architecture overall (Starlark sandboxing, hash-pinned plugins with AutoMTLS and `SkipHostEnv`, nonce-framed records, `os.OpenRoot` for modules), but fix **1–6 first** (symlink root escalation in `file_unpack`/`file_set`, `Redactor` data race, `SR_NONCE` leak in `ps`, and unredacted `params.json`/`inventory.json` and `inventory show` errors).

- **Lean:** -15 lines, -1 dependency (`github.com/joho/godotenv`) possible.
- **Not checked:** Live container/VM lab tests (`make lab`, `make lab-vms`), fuzz runs (`make fuzz`), generated protobuf code (`pkg/plugin/v1/*.pb.go`), and Starlark logic inside `showcases/*/*.star` (reviewed all `.sh` files under `showcases/`, `internal/remote/sh/`, `internal/std/sh/`, `packaging/`, and `test/`).
