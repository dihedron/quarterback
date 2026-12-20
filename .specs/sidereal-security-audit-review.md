# Sidereal — review of the security audit

- **Reviews:** [`sidereal-security-audit.md`](sidereal-security-audit.md), 20 findings on commit `e911859`
- **Date:** 2026-12-20
- **Status:** The original assessment below describes `e911859`. The branch through `14dadcf` contains the first round of changes. The follow-up below covers findings 1, 2, 5 and 17.

## Remediation record

| Finding | Initial change | Follow-up and evidence |
| --- | --- | --- |
| 1 | `80d18e4` | `internal/std/file.go` stages the upload under a private directory in /tmp. The target checks available space for the upload. Decompression must finish successfully before tar runs. Cleanup runs on success and handled errors. See `TestUnpackCleansFailedUpload` and `TestUnpackIgnoresArchiveTarSymlink`. |
| 2 | `a1f6417`, `d253ee0` | `sr_trusted_parent` in `internal/remote/sh/srlib.sh` rejects root writes and attribute changes below a directory that another account can change. The first version also refused `/tmp`, `/var/run` and, on Ubuntu, `/var/log`; the rule now allows sticky directories, links made by root, and groups of the system. `file.link` and `file.absent` follow the same rule. The lab checks what is refused and what is not |
| 5 | `c62a745` | `internal/command/play/play.go` defers snapshots until run exit, including handled failures. `TestLateSnapshot` registers a value during play execution and checks both files. See §12 and B-1 for resume semantics. |
| 17 | `c0d2023` | `sr_fetch` restricts redirects of HTTPS to HTTPS, which only curl can do. wget is accepted for HTTP, and for HTTPS if the play gives a checksum. `TestLibraryEveryShell` checks curl arguments and refusal without curl. |

**Operating limits.** Use the directory owner's identity for shared trees. Root extraction requires trusted archive contents and a trusted destination tree, including existing descendants. The checks cover the destination path and cannot make every filesystem operation atomic. See the [§10 threat model](sidereal-core-engine.md#10-remote-execution). Free space can change after the upload check. Abrupt loss of the controller or target can prevent cleanup or snapshot creation. Mark sensitive inputs at source because later registration cannot change earlier events.

**Verification.** The uncached race suite and Docker integration lab passed on the follow-up tree. The lab covered Debian, AlmaLinux and Alpine. The LXD VM suite and both CIS showcases ran after the corrections to 2 and 16. `file.link` and `file.absent` came after the showcases; both labs ran again with them. The shell tests check redirect policy with command doubles.

**Finding 16.** `19c8c51` recognised an unknown CA by a text that the library does not use, so `--accept-new-hostkeys` refused a new host whose certificate came from another CA. The text is corrected, and `TestCertificates` covers the case.

**Other findings.** 3 `1d223f9`, 4 `0d56c4d`, 6 `671edf4`, 7 `c9acbb7`, 8 `11f2131`, 9 `85f7ffc`, 10 `7767a19`, 11 `a6eea41`, 13 `c7d0f8a`, 14 `2e42067`, 15 `4ed87b7`, 16 `19c8c51`, 18 `2ddd02a`, 20 `14dadcf`. Finding 19's tests shipped with 1–3. Finding 12's crash claim was a false positive. Commit `776be53` added defensive validation anyway.

## Original assessment

Each finding was read against the code. Those marked *reproduced* were also run: in a scratch copy of the repository, or in throwaway containers of Debian 13 and Alpine 3. The others were judged from the code alone. The lab was not used.

## Result

Most findings hold: 16 marked yes, 3 in part, and 1 (12) does not. The weak point is the fixes. **Do not apply those of 1, 2, 13 and 16 as written:** 1 and 2 leave the hole open, 13 loses data on Alpine, 16 refuses valid hosts.

| # | Finding | Holds? | Audit says | Our priority | Proposed fix |
| --- | --- | --- | --- | --- | --- |
| 1 | `file.unpack` writes through a planted link | Yes, reproduced; worse than described | must | **must, first** | Not enough |
| 2 | `chown` and `chmod` follow links | Yes, reproduced | must | **must, with 1** | Not enough |
| 3 | Data race in `Redactor` | Yes, reproduced: a secret got through | must | **must** | Sound |
| 4 | The nonce shows in `ps` | Yes, reproduced; the attacker is narrower | must | should | Sound |
| 5 | Plain secrets in the run record | Yes, reproduced | must | **must** | Sound, with a decision to take |
| 6 | `inventory show` can print a secret | Yes, from the code | must | **must** | Sound |
| 7 | `$PATH` before the fixed one for `sudo` | Yes; the gain is small | must | should | Sound |
| 8 | `via = "target"` accepts any scheme | Yes, reproduced | must | should | Sound |
| 9 | `file.tempdir` accepts `..` | Yes in the code; no boundary is crossed | must | nice to have | Sound |
| 10 | `file.unpack` accepts a relative `dest` | Yes, reproduced | must | should | Sound |
| 11 | `env` with `LC_ALL` breaks the records | Yes, reproduced, not for `IFS` | must | should | Half of it is enough, the other half is not |
| 12 | `lease_release.sh` validates less | No: the crash does not happen | should | nice to have | Harmless |
| 13 | `dd bs=1` is slow | Yes, measured | should | should, for large files | **Harmful** |
| 14 | Completion and odd file names | In part, reproduced for bash and fish | should | nice to have | Sound for bash |
| 15 | Modes of logs and profiles, `.env` messages | In part | should | nice to have | Sound |
| 16 | A rejected host certificate, then `--accept-new-hostkeys` | Yes, from the code | should | should | **Harmful** |
| 17 | Redirect from `https` to `http` | Yes, from the code | should | should | Sound; `curl` needs it too |
| 18 | `sed` with a raw argument in a showcase | Yes, reproduced; this play never triggers it | should | nice to have | Sound |
| 19 | Missing tests | Yes | should | with 1, 2 and 3 | Sound |
| 20 | `awk -v`, `godotenv` | In part | nice | nice to have | Sound |

## Must fix

### 1 and 2: root works by name in a directory that somebody else owns

Findings 1 and 2 are two cases of one problem, and need one design. The precondition is the same: the play uses `_become`, and an unprivileged user owns the directory, such as `/srv/app`. That user can rename, replace and link anything in it at any moment.

What we saw, in a directory owned by `www-data`, with `fs.protected_symlinks=1`:

| Case | Result |
| --- | --- |
| `$archive.tar` is a link to a file of root | Root overwrites the file |
| `$archive` is replaced before it is unpacked | **Root unpacks the attacker's archive: a setuid program owned by root.** The audit does not mention it |
| The file made by `sr_mktemp` becomes a link before `cat >"$new"` | Root overwrites the target. Every operation that writes a file works this way (`sr_write_atomic`, `file_write.sh`, `file_download.sh`). The audit does not mention it |
| `chown` or `chmod` on a link | Changes the target |
| `chown -h` on a link | Safe |
| `chown -h` when a **parent** directory is a link | Changes the target |

One correction: `fs.protected_symlinks` protects only sticky directories that everybody can write to, like `/tmp`. Who owns the link does not matter in `/srv/app`; the kernel does not check there at all.

**Why the proposed fixes are not enough**

- 1: putting only the decompressed `.tar` in a private place leaves the archive itself replaceable, which is the worse hole. The archive has to be uploaded outside `dest` too.
- 2: testing `[ ! -L ]` right before `chown` makes the race shorter and does not end it. `chown -h` ends it for the last part of the path only, and `chmod` has no portable equivalent.

**Direction for the fix**

1. `file.unpack`: make a directory with `sr_mktemp -d` in `/tmp` (mode 0700, of the user that runs the scriptlet) and keep both the archive and the `.tar` there. `/tmp` is sticky, so nobody else can rename it. Check the space in `/tmp`, and remove the directory if the upload fails. `tar` still writes into `dest` by name, so a race remains there.
2. Attributes: use `chown -h`, and test the type right before. Say in the spec what remains.
3. Decide the general case in the specification before writing code, because POSIX shell cannot close it: there is no `openat` and no `O_NOFOLLOW`. Candidates: refuse to write as root in a directory that another user can change (`sudoedit` has a similar rule), with an option to accept it; warn only; or document `_become_user` with the owner of the directory, which removes the problem because no privilege is crossed.

The threat model of §10 has no row for this. It needs one, whichever option is chosen.

**A fix has to prove:** as root, with a directory owned by another user: a link at the place of each temporary file, an archive replaced between upload and unpacking, and a link as a parent directory. These need root, so they belong in the container lab.

### 3: data race in `Redactor`

Correct in every point. With `-race`, adding and masking at the same time gives many reports, and **our test also saw a registered secret leave unmasked**. This is not a theoretical leak: plays resolve secrets in `parallel` while other hosts emit events.

The fix is right: `Add` works on a clone and then swaps it. No reader changes. The same test goes into `redact_test.go` (finding 19); CI does not run `go test -race` today, and has to for that test to be useful.

### 5: plain secrets in the run record

Correct. `-p api_token=...` is `***` in `events.jsonl` and plain text in `params.json`; a variable `db_password` is plain text in `inventory.json`. The files have mode 0600 in a directory of mode 0700, so this matters when a record is copied, archived or attached to a ticket.

- Reuse the function that masks event attributes, so that the two cannot drift apart.
- It masks by name and by the secrets known so far. The snapshot is taken before most secrets are resolved, so a later secret that also appears in a variable stays in plain text. Either mask again at the end of the run, or write that limit down.
- **Decision to take:** `play resume` (B-1) may need the real parameters, and masked ones cannot be used again. Asking for them again on resume seems right, and belongs in the spec of B-1.

### 6: `inventory show` can print a secret

Correct. `play run` masks the error before printing it; `list()` does not, and the error of a plugin that fails while it is configured carries the end of its standard error. The fix is right.

Related, and not in the audit: `inventory show` prints the values of all variables, so `db_password = "..."` appears on the terminal. It may be what the user wants, but `config show` masks such values. Decide it together with this one.

## Should fix

### 4: the nonce shows in `ps`

The nonce is in the command line of `sudo` when there is a `become_password`, and only then. The conclusion, "any local user", goes too far. To forge a record, a process must write to the output of the scriptlet, and another user cannot: opening `/proc/PID/fd/1` of a process of root is refused (tried). What remains is a program started *by* the scriptlet that has dropped its privileges, for example a service's own tool. A process with the same rights as the scriptlet could forge results anyway, which §10 accepts.

The fix is right and small: a second random word for the loop that skips the password.

### 7: `$PATH` before the fixed one

Correct, and worth changing. The gain is limited: to put a program in the `PATH` of the login user, one usually has that user's account, and can then change its shell start-up files and read the password there. The change helps against a directory in `PATH` that others can write to.

`TestBecome` relies on the present order and fails with the new one, as the audit says: the test needs another way to find its false `sudo`. Keep `$PATH` after the fixed directories instead of dropping it, for systems that have `sudo` elsewhere.

### 8: any scheme with `via = "target"`

Reproduced: `file://` copies a file of the host. The URL comes from the play, whose author can run any command there, so this is a difference between the two values of `via` more than an attack. It becomes one if a play takes the URL from outside. `--proto` and `--proto-redir` work as proposed. Check the scheme before the first change, so that both values of `via` give the same `invalid_argument`.

### 10: relative `dest` in `file.unpack`

Reproduced: a relative `dest` is accepted and lands in the directory the session starts in, and `dest = "-x"` makes `unzip` fail with a confusing message. No attacker is involved; it breaks the rule of §6 that paths on a host are absolute. One line, as proposed.

### 11: `env` with `LC_ALL`

Reproduced with bash and with BusyBox, with the default interpreter too, so Alpine is affected and not only `interpreter = "bash"`. dash is not affected. The error is `broken result record: log - is not 4 bytes long`.

- **Moving the exports behind `srlib` does not fix it.** `srlib` only defines functions, and `sr__rec` counts when it is called. A script that sets `LC_ALL` itself fails in the same way, with no `env` involved.
- The fix is the last part of the proposal: `sr__rec` counts with `LC_ALL=C`, in a subshell or with the old value put back. That alone is enough.
- We could not confirm the part about `IFS`: records were correct with `IFS` set to `/` and to digits, in bash, dash and BusyBox. We found no reason to refuse it.

### 13: `dd bs=1`

Measured on Debian: 22 ms for 20 kB, 0.9 s for 1 MB, 14 s for 16 MB. For ordinary scriptlets the cost is small; it matters for large files given with `src` that also use `stdin` or a `sudo` password.

**Do not use `head -c N`.** The audit calls it standard, but the one of BusyBox reads ahead. On Alpine, `printf '0123456789REST\n' | { head -c 10 >/dev/null; cat; }` prints nothing: what follows the script is lost. Here that is the standard input of the script, so a file could be written empty or cut. It would work on Debian and fail on Alpine only, and only when both parts arrive together.

Options: send the script on its own and the input after it has confirmed that it started; refuse or warn about very large scripts together with `stdin`; or use `dd` with a larger block where `iflag=fullblock` is supported, after a feature test. Any choice must pass on BusyBox with script and input in one write.

### 16: rejected certificate and `--accept-new-hostkeys`

The fall-back exists as described: with `--accept-new-hostkeys`, an expired certificate of a trusted CA ends with the plain key accepted. The comment in the code says that this follows OpenSSH; being stricter here is reasonable, because the operator has set up a CA for that host.

**The proposed test is wrong.** It takes "not a `*knownhosts.KeyError`" to mean that a trusted CA rejected the certificate. `golang.org/x/crypto` also returns a plain error, `ssh: no authorities for hostname`, when **no** CA applies to the host. With the proposed change, a host that shows a certificate is refused even if its plain key is in `known_hosts`. We tried it: `TestCertificates` fails.

A correct fix has to know whether a CA of `known_hosts` covers the host, and refuses only then. The `knownhosts` package does not export that answer: we either recognise its message, which can change, or read the `@cert-authority` lines ourselves. It needs tests for: expired and trusted CA, wrong principal and trusted CA, and no CA with a known plain key, which must still pass.

### 17: redirect from `https` to `http`

Correct for the controller. `sr_fetch` has the same gap on the target, which the audit does not mention: `curl` needs `--proto-redir =https` when the URL starts with `https`, and `wget` has no such option that works everywhere. Downloads are covered by `sha256`, unless `insecure = True`.

### 19: missing tests

Agreed. They come with the fixes of 1, 2 and 3, written first.

## Nice to have

- **9, `file.tempdir`.** The test on the path is weak, but the `rm -rf` runs on the host that gave the answer, with the rights it already had. Root on a host can delete its own files without us; nothing reaches the controller or another host. Apply the stricter check anyway, since it is one line.
- **12, `lease_release.sh`.** The central claim is wrong. The numeric test is the condition of an `if`, where `set -e` does not apply: with `abc` in the place of the number, dash, bash and BusyBox print a message and go on (tried). The lease is then left to expire. Only root or the login user can change the file, because `lease_take.sh` refuses a directory of anybody else. Reading the number as `lease_take.sh` does is tidier, nothing more.
- **14, completion.** File names with spaces are split in bash: reproduced. The second claim is wrong for bash and zsh: `$w` is inside double quotes in what we generate, so `*` is literal. It is true for fish, with no effect beyond odd suggestions.
- **15, `cmd/sidereal/init.go`.** The message "successfully loaded" after an error, and the messages before the logger is set up, are real. The files do get the mode the umask gives, and 0600 is better. A heap profile holds sizes and call stacks, not the content of memory, so the reason given is wrong.
- **18, `setup_bootloader.sh`.** `sed` fails with `console=/dev/ttyS0`. The play only passes `audit=1` and `audit_backlog_limit=8192`. Worth fixing because showcases get copied.
- **20, `awk -v`.** Escapes are expanded, as said. In `service.sh` this is used for OpenRC only, so names of systemd units never get there. `godotenv` is part of a start-up file shared with other projects: dropping it is a question for all of them, not a fix.

## Original order of work

1. **3, 5, 6** with their tests: small, independent, and they stop secrets from getting out.
2. **1 and 2**, after the decision about directories of other users and its row in the threat model of §10. The private directory for `file.unpack` does not have to wait for that decision.
3. **4, 7, 8, 10, 11, 17**: small changes. Those in `internal/remote` need `make lab`.
4. **16 and 13**, with fixes of our own.
5. The rest, when the files are touched anyway.

See the remediation record above for changes since this review.
