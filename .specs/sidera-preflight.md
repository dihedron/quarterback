# sidera: `course preflight` (static checks)

Status: **approved** (2026-12-23), with the decisions of §9. The second part of milestone M9 (`sidera-plan.md`). It makes the row of spec §13 real: "Resolve loads, validate every operation call statically where argument values are literals, check futures are joined, check that the files named by `src` exist". `course test` and Git modules come in specs of their own.

## 1. Purpose

`sidera course preflight COURSE` finds mistakes without a fleet, a plugin call or a host: a misspelled argument, a missing required argument, a literal of the wrong type, an operation that does not exist, a future that escapes, a `src` file that is not there. It runs in a second, in CI and in an editor's save hook, before anything reaches a host.

M9's acceptance: "lint finds a misspelled argument without running anything".

## 2. What exists

`course preflight` already loads the course (each module's top level, under the step budget), checks the entry function and the parameter declarations, and reports `src` arguments of `cmd`, `file` and `local` that name no file of the project (`Loader.sources`, a shortcut: literals only, and only namespaces loaded under their own name). At run time, a future never joined fails its task (`sched.reap`).

This spec adds the static checks of operation calls and of futures, and folds the `src` check into the first.

## 3. Operation calls

### 3.1 Which calls

Preflight parses every module of the project the course loads (`//` labels; `@std` modules are the engine's own and are tested with it) and resolves its identifiers with `go.starlark.net/resolve`. A call `NS.NAME(...)` is an operation call when `NS` is bound, at module level, to an operation namespace:

- by `load("@op//ns", "ns")` or `load("@op//ns", alias = "ns")`;
- by a load from another module of the project whose global of that name is an operation namespace (a module that re-exports `lxd`).

A local variable, a parameter or a comprehension variable that shadows the name is not a namespace; the resolver's scopes decide. A call through any other expression (`ops = lxd; ops.instance(...)`, `getattr(lxd, "instance")`) is not checked statically: the operation checks it when it runs.

### 3.2 What is checked

For an operation call, with the operation's descriptor from the plugin's manifest (plugins start as today, only as far as their manifests, without settings; no operation runs):

| Check | Finding |
| --- | --- |
| `NAME` is an operation of `NS` | `lxd has no operation instanc (did you mean instance?)` |
| Positional arguments: one (a host or an endpoint) for operations on hosts and APIs, none for the others | as at run time |
| Every argument name is an input of the operation, or one of the options `_become`, `_check`, `_name`, `_timeout` | `lxd.instance: no argument imgae (did you mean image?)` |
| Every required input is given | `lxd.instance: missing argument name` |
| A literal value has the input's type, and passes its enum and range | as `RecordType.build` reports at run time |
| A literal option is valid (`_timeout` parses, `_become` is a user name, `_become` only on operations on hosts) | as `options.split` reports at run time |
| A literal `src` of `cmd.*`, `file.*` and `local.*` names a file of the project | as now |
| The commands of the scripts of `cmd.*` and the packages of `pkg.package` are in the base set or the module's `TOOLS` (`sidera-module-tools.md` §4.1) | `script cis/x.sh: line 3: runs curl, which the module does not declare in TOOLS` |
| A literal reference of `secret()` parses, and its backend is built in or served by a pinned plugin (`sidera-secret-sources.md` §3.1); the finding names the backend, never the location | `secret: no plugin in sidera.lock resolves "vault"` |
| A literal pattern of `re.*` compiles (`sidera-course-text.md` §2.3) | `re.search: pattern does not compile: error parsing regexp: missing closing ): ...` |

A **literal** is a string, number, `True`, `False` or `None`, or a list, tuple or dict made of literals. Anything else (a name, a call, an f-string's `%`, an attribute) is not checked; the call's other arguments still are.

A call with `*args` or `**kwargs` gets no check of names, count or required inputs, since the arguments are not known; its literal keyword arguments are still type-checked.

The suggestions ("did you mean") take the nearest name by edit distance, at most 2, and none when two are as near.

The checks reuse the run-time code (`RecordType`, `Type.Check`, `options.split`) on the literal values, so preflight and apply cannot disagree on a literal.

## 4. Futures

Spec §7: "A `Future` must be joined in the function that created it; the resolver rejects programs where a future escapes (is returned or stored) without being joined."

Within each function body (and the module's top level), preflight tracks the **future names**: a local bound by an assignment whose right side is `spawn(...)`, a list comprehension whose element is `spawn(...)`, or another future name. A future name, or a `spawn(...)` call, may appear only:

- in the arguments of `join(...)`, directly or as an element of a list literal;
- on the right side of an assignment to another local (which becomes a future name), or as the iterable of a list comprehension that builds such a local (`gs = [f for f in fs]`). A `for` loop over futures is a finding: the comprehension does what it would.

Any other use is a finding: `a future of spawn at web.star:12 escapes without join: returned`, `... stored in an attribute`, `... passed to deploy()`. A future name that never reaches a `join` in its function is a finding too: `the future fs (web.star:12) is never joined`. `spawn` and `join` are the builtins only when the resolver binds them as predeclared.

The rule is stricter than the run-time check, by design: it rejects passing a future to a helper even when the helper joins it.

## 5. Output and exit code

Each finding is one line: `FILE:LINE:COL: MESSAGE`, in the order of the modules and then of the lines. All findings are reported, not only the first. On no finding, the output is as now (`label:entry: ok`, modules, params).

Exit codes: 0 when there is no finding; 3 (usage) when there is any, as for every other error of preflight. `-o json` is out of scope.

## 6. Threat model

Preflight runs on the operator's own project, as `course apply` does, so the course is trusted as much as there. What it adds:

- **Parsing and walking source text**: bounded by the parser; the walk visits each node once and keeps no state beyond one module. A fuzz target (`FuzzPreflight`) feeds source text to the checks and fails on a panic.
- **Plugin manifests**: preflight reads the descriptors through the same `plugin.Open(Manifests: true)` as today, which checks each plugin against `sidera.lock`. No operation is called and no endpoint is connected, so no secret is resolved and no host or API is reached.
- **Module top levels** still run, under the step budget, as today: preflight needs the globals of re-exporting modules. Top levels cannot call operations (no task), so this reaches nothing outside the controller.
- **Findings** quote names and positions, never argument values, so a literal secret in a course is not echoed. (A literal secret is itself a problem: secrets come from `secret()`.)

## 7. Acceptance

1. A course with `lxd.instance(lx, imgae = "...")` fails preflight with `no argument imgae (did you mean image?)` at its line, with no operation run and no host reached; a test checks it against a fake manifest.
2. Each row of §3.2 and each case of §4 has a unit test, both the finding and its absence on correct code; the lab courses of this repository and of veho, ligo, drun and netcheck pass preflight with no finding.
3. `FuzzPreflight` runs without failure in `make fuzz`.
4. Coverage of the new code at 80% or more.

## 8. Out of scope

- Type inference across variables (`image = "x"; lxd.instance(image = image)` is not checked).
- Checks of the results' fields (`r.out.adress`): records come from the manifest too, and are backlog.
- `@std` modules and `@git` modules (Git modules are a later part of M9).
- `-o json` findings for editors.

## 9. Questions

1. Should a finding of §4 (futures) be a warning instead of an error, given it is stricter than the run? Decided: an error, as spec §7 says "rejects".
2. Should preflight also run, by default, before `course apply` and `course simulate`? Decided: no, not in this spec; it is cheap, so it may become a default later.
