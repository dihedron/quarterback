# What a module needs and provides on its hosts

- **Status:** Implemented in 0.8.0 (approved 2026-12-25)
- **Backlog:** B-35
- **Spec sections:** core engine §3 (modules), §6 (`cmd`, `pkg`, preflight), §8 (no hidden state), §10 (target requirements, feature tests); `sidera-preflight.md`

## 1. Goal

A module runs on a target with a POSIX `sh` and the required tools of §10, and nothing else, unless it says so. Each module declares, in its first lines:

- the **required** tools it runs that the target must already have (`systemctl`, `psql`);
- the **optional** tools it uses when a host has them, and does without otherwise (`jq`);
- what it **provides**: the packages it installs and the tools they, or the files it unpacks, bring (`postgresql-16`, `psql`).

Which commands a module runs is a syntactic question: `course preflight` answers it without a fleet or a host, and fails a module whose scripts run a tool it does not declare, or that installs a package it does not declare. A module never installs anything silently.

Today a script given to `cmd.sh` is opaque: a missing `curl` fails in the middle of a run, after other changes, with the shell's `curl: not found` (exit 127), and a module may install packages nobody reading it expects.

## 2. The declaration

A module declares with a predeclared `tools()` assigned to the global `TOOLS`, as a course declares its parameters with `PARAMS = params(...)`:

```python
load("@op//cmd", "cmd")
load("@op//pkg", "pkg")

TOOLS = tools(
    required = ["systemctl"],
    optional = ["jq"],
    provides = provides(
        packages = ["postgresql-common", "postgresql-*", "patroni", "python3-psycopg2"],
        tools = ["psql", "pg_ctlcluster", "patronictl"],
    ),
)
```

- `required`, `optional`, `provides.tools`: names of commands, matching `^[A-Za-z0-9_][A-Za-z0-9_.+-]{0,127}$`; a name in two lists, or one of the base set (section 3), is refused.
- `provides.packages`: package names for `pkg.package`, exact or with one trailing `*` (`postgresql-*` covers the major versions a setting chooses), or `*` alone, for a module that installs what its parameters name: explicit, and shown by `module show`.
- `TOOLS` is a literal: lists of string literals, no expressions, so preflight reads it without running the module. Anything else fails the module's load with `invalid_argument`.
- A module without `TOOLS` declares nothing: its scripts may use the base set only, and it installs nothing. This holds for every module of a project, the course's entry module included; `@std` modules are the engine's own, and test files (`*_test.star`) answer for none: they reach no host. The course `sdktest.Idempotent` writes is a test file, since it tests an operation, not a module.
- The calling module is the innermost frame of the call stack in a module's source: builtins in between (`attempt`, `retry`, `parallel`) do not count.
- Declarations do not add up across modules: each module answers for the scripts and the installs written in it. A course that calls the Patroni module needs no `psql` of its own; a course that runs `psql` itself declares it.

A new `sidera module show LABEL` (the verb that displays an object) prints the declaration, as the manual of each library module does.

## 3. The base set

What every module may run without declaring it:

- the builtins of the script's interpreter (`interpreter = "sh"`: the POSIX special and regular builtins, `command`, `test`/`[`, `printf`, `read`, `echo`...; `bash`: also its own);
- `sh` and the required utilities of §10: `cat printf mkdir rmdir mv rm chmod chown ls sed awk od dd cut id date` (`sh` only as a shell fed a quoted here-document, 4.1.3);
- the functions of `srlib` (`sr_*`) and the functions the script defines itself (the `check` and `apply` of a `cmd.ensure` file).

`sudo` and `doas` are the engine's (`_become`) and are not for scripts.

## 4. The checks

### 4.1 Statically, by `course preflight`

For every module of the project the course loads (as `sidera-preflight.md` §3.1 finds operation calls):

1. **Scripts.** Each script given to `cmd.sh`, `cmd.query` and `cmd.ensure` (`script`, `check`, or the file named by `src`) and each `line` of `cmd.raw` is parsed with `mvdan.cc/sh/v3/syntax`, in the dialect of its `interpreter` (`sh` is POSIX: a bash-ism in an `sh` script is a finding). Every command it runs, in pipelines, subshells, command substitutions and functions, must be in the base set or in the module's `required`, `optional` or `provides.tools`.
   - Finding: `patroni/cluster.star:120: script patroni/cluster_bootstrap.sh:14 runs curl, which the module does not declare`.
2. **Commands without a shell.** The `argv[0]` of `cmd.run` follows the same rule, by its base name.
3. **Unresolvable commands are errors.** A command whose name is not a literal word (`"$tool" -x`, `$(which curl)`, `exec "$@"`), code run as text (`eval`, `.`, `source`, a shell: `sh -c`, `bash script.sh`), a wrapper that runs other commands (`xargs`, `env CMD`, `nohup`, `timeout`, `nice`, `setsid`, `chroot`, `su`, `flock`, `unshare`, `nsenter`, `strace` and the like, `find -exec`), and a script or `argv[0]` that is not a literal in the Starlark source, fail with a finding: what preflight cannot read it cannot vouch for. A module rewrites the call with literal names: a loop over `find`'s output, a `case` instead of a command in a variable. `command NAME` and `exec NAME` are read as `NAME`; `command -v NAME` is a lookup, not a run. `trap` is read when its action is a literal.
   - **Shells fed a literal.** `sh -s [ARG...] <<'EOF'` and `bash -s`, a quoted here-document being their program, are read, the program in that shell's dialect; and so is a wrapper of the list before them, `unshare -m sh -s ARG <<'EOF'`. The wrapper and the shell are then commands the module runs (`bash` and `unshare` are declared; `sh` is in the base set). An unquoted here-document expands, and is refused.
4. **Installs.** A `pkg.package` whose `name` is a literal must match `provides.packages`; one that is not a literal is checked at run time (4.2).

Findings are errors: `course preflight` exits with 1. Scripts of `src` files are read once per file.

### 4.2 At run time

What is not a literal in the source is known when the call runs, so the same checks run there, before the operation reaches a host:

- the text of a script built in Starlark, and a computed `argv[0]`, are parsed as in 4.1;
- a `pkg.package` name is matched against the `provides.packages` of the module whose code makes the call (the innermost frame of the Starlark call stack that belongs to a module of the project).

A failure is `kind = "undeclared"`, naming the module, the call site and the tool or the package, and changes nothing. It is not a preflight kind: check mode fails on it too.

### 4.3 On the hosts

Only `required` tools are looked for on hosts. Before the first operation a module's code runs on a host, the engine checks that module's `required` on that host, through the feature test of §10 and its per-run cache, as the login user (as `Executor.Features` does for every operation), with the preamble's fixed `PATH`: a tool that only root's `PATH` has is not found. A missing one fails that operation with `kind = "missing_tool"`, naming the module, the host and every missing required tool, sorted: "patroni/cluster.star: host node2: needs systemctl, which is not installed". In check mode it is a warning, as every `missing_tool` (`preflightKinds`).

`provides.tools` are not looked for: the module brings them. `optional` tools are not looked for either; a module that wants to know asks, with a value (section 5). A tool a module runs on some of its hosts only (`getenforce` on the SELinux ones) is optional: `required` is looked for on every host the module touches.

## 5. Optional tools: `facts.tools`

A query operation of the `std` plugin, in `facts`:

```python
t = facts.tools(h, names = ["jq"])
if "jq" in t.paths:
    cmd.sh(h, src = "lib/report_jq.sh")
else:
    cmd.sh(h, src = "lib/report_awk.sh")
```

- `names`: 1 to 64 tools, each in the module's `optional` or `required`, or of the base set; another name is `undeclared` (4.2).
- Output: `paths`, each tool found to what `command -v` prints for it; `missing`, the others, sorted.
- A query: never a change, runs in check mode; fan-out, Unknown, durability and the logbook as for any operation.

## 6. Threat model

| ID | Threat | Mitigation |
|---|---|---|
| **T-TOOLS-01** | A module installs software its readers do not expect (supply chain, a larger attack surface on the hosts) | Every `pkg.package` of a module matches its `provides.packages`, statically where literal and always at run time (4.2); the declaration is in the module's first lines and in `module show`. |
| **T-TOOLS-02** | A script hides the commands it runs from the check | Command names must be literal words; indirect execution (`eval`, `sh -c`, `xargs`, `find -exec`, a variable as a command) is a finding (4.1.3), and scripts built at run time are parsed at run time (4.2). What remains is a declared tool that runs others by itself (`make`, `ansible`): declaring it is declaring that. |
| **T-TOOLS-03** | A crafted script makes the parser misbehave (a hang, a crash, memory) | Scripts are at most 1 MiB (the existing limit of `src`); the parser is fuzzed (section 7); a parse error is a finding, never a panic. |
| **T-TOOLS-04** | Shell injection through a tool name sent to a host | Names match the pattern of section 2 before any host is contacted; the probe takes them as arguments, never as script text (§10, Invocation). |
| **T-TOOLS-05** | A hostile host answers the probe with a crafted path | Values pass the protocol's limits and the control-character filter of what hosts print (§11); a value that is not one line of at most 4096 bytes fails with `kind = "protocol"`. A host is trusted to run its own programs, as with every `cmd`. |

## 7. Tests (before the code)

- `internal/lang`: `TOOLS` parsing (literals only, the name pattern, duplicates, the base set refused, `*` only at the end of a package); a module without `TOOLS`.
- The script check, table-driven: commands in pipelines, `$( )`, backquotes, subshells, functions, `if`/`case`/`for`; builtins of `sh` against `bash`; a bash-ism in `sh`; every form of 4.1.3; `srlib` functions; `cmd.ensure` files with `check` and `apply`; `argv[0]` with a path (`/usr/bin/curl` is `curl`).
- `course preflight` on a project: findings with call site and script line, exit code 1; the module library's modules pass once declared.
- Run time: a computed script and a computed `pkg.package` name, accepted and refused; the frame that answers when module A calls module B.
- Hosts: `required` missing (`missing_tool`, once per module and host, warning in check mode); `provides.tools` not probed; `facts.tools` found, missing, undeclared name.
- Fuzz targets: the script check over arbitrary text and both dialects; the `TOOLS` reader; the probe's records.
- `make lab`: Debian, AlmaLinux and Alpine (BusyBox applets count as tools: `command -v` finds them).

## 8. Changes outside the engine

- Core spec: §3 (Modules) gains `TOOLS`; §6 (`cmd`, `pkg`, Preflight) points here; §10 says a module may use the base set and its declaration only. `sidera-preflight.md` gains the check of 4.1.
- A new dependency, `mvdan.cc/sh/v3` (pure Go, BSD-3-Clause), for its `syntax` package only; the manual names it (Part V, the runtime).
- The manual: writing a module's `TOOLS`; the findings and how to rewrite an indirect command.
- The courses of this repository (showcases, the lab, `docs/example`) and the five modules of sidera-module-library get their declarations in the same release, since preflight fails without them (no backward compatibility before v1, AGENTS rule 8). The library's manuals print each module's declaration, and its docs test checks it is there.
- Backlog B-35 points to this spec.
