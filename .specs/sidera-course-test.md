# sidera: `course test` (tests with mocked operations)

Status: **approved** (2026-12-23), with the decisions of §11. The third part of milestone M9 (`sidera-plan.md`). It makes the row of spec §13 real: "`sidera course test lib/web_test.star`: Run Starlark tests against mocked operations (`mock.op("pkg.package", returns=...)`)". Git modules come in a spec of their own.

## 1. Purpose

A course is code, and its logic deserves tests that run in a second, in CI, with no host, no plugin call and no network. Examples are which hosts a role selects, what a template renders, what happens when a step fails or when a package is already at the right version, and whether a fan-out joins what it spawns. `course simulate` asks the real hosts. `course test` asks nobody: every operation answers what the test says it answers.

## 2. Test files

- A test file is a module whose name ends in `_test.star`, anywhere in the project. It loads what it tests like any module: `load("//web.star", "deploy")`.
- A **test** is a top-level function of a test file whose name starts with `test_` and that takes one parameter, `ctx`. Tests run in the order of the file.
- Test files get two more predeclared names, `mock` and `assert`. Other modules do not get them: a course cannot mock itself.

```python
load("//web.star", "deploy")

def test_deploy_installs_then_restarts(ctx):
    web = [host("web1"), host("web2")]
    mock.op("pkg.package", returns = {"version": "1.25.3"}, changed = True)
    mock.op("service.restart")
    deploy(ctx, web)
    assert.eq(len(mock.calls("pkg.package")), 2)
    assert.eq(mock.calls("service.restart")[0].host, "web1")

def test_deploy_stops_on_a_failed_install(ctx):
    mock.op("pkg.package", fails = "precondition", message = "no repository")
    assert.fails(lambda: deploy(ctx, [host("web1")]), "no repository")
    assert.eq(mock.calls("service.restart"), [])
```

## 3. `mock`

| Builtin | What it does |
| --- | --- |
| `mock.op(name, returns = {}, changed = False, diff = "", fails = None, message = "", answer = None)` | From now until the test ends, every call of the operation `name` answers so. `returns` is the output record. `fails` is an error kind (`precondition`, `unreachable`, ...), and the call then fails with `message`. `answer`, a function, gets the call (below) and returns a dict with any of `returns`, `changed`, `diff`, `fails` and `message`. It answers per call, for answers that depend on the host or the arguments. A later `mock.op` of the same name replaces the earlier one |
| `mock.calls(name)` | The calls of `name` so far, in order of completion: each has `host` (its name, or `None`), `endpoint` (its name, or `None`), `args` (a dict of the arguments as the operation got them, defaults included) and `options` (`_become`, `_name`, `_timeout`) |

- **Validation:** `name` must be an operation of an installed plugin (`sidera.lock`). The plugins start only as far as their manifests, as in preflight. `returns` is checked against the operation's output schema when `mock.op` is called, so a mock cannot return what the real operation never would. A field left out takes the zero value of its type. The arguments of each call are checked against the input schema as in a run.
- **No mock:** a call of an operation with no mock fails the test: `no mock for pkg.package (web.star:12)`.
- **`local.read` is real:** with no mock, `local.read` reads the project's file, through the Check of `std`, as in a run: it changes nothing and reaches nothing outside the project, and it lets a test render a module's real templates. `mock.op("local.read", ...)` replaces it as for any operation.
- **Endpoints:** a `connect` operation has a default answer, an endpoint and nothing else. It can be mocked to fail.
- **Results:** a call's Result is the one a run would give: `changed`, `diff`, `out`, and `Outcome` under `attempt`. Failure policies, `max_fail`, `retry` and `at_end` behave as in a run. `retry` does not sleep.

## 4. `assert`

| Builtin | Fails the test when |
| --- | --- |
| `assert.eq(got, want, msg = "")` | `got != want`; the message shows both |
| `assert.ne(got, other, msg = "")` | `got == other` |
| `assert.true(cond, msg = "")` | `cond` is false |
| `assert.contains(container, item, msg = "")` | `item not in container` |
| `assert.fails(fn, match = "")` | calling `fn()` does not fail, or fails with an error that does not contain `match` |

`fail(msg)`, which Starlark already has, fails the test too. A test passes when it returns.

## 5. What a test sees

- **`ctx`**:
  - `ctx.mode` is `"test"`.
  - `ctx.params` are the course's parameters bound from `-p` and their defaults, when the test file declares `PARAMS`. Otherwise they are empty.
  - `ctx.fleet` is the fleet of `-f` when one is given. Otherwise it is empty, and tests make hosts with `host(...)`.
  - `ctx.run_id` is fixed (`"test"`) and `ctx.now` is fixed (2000-01-01T00:00:00Z), so tests are deterministic.
- **Secrets:** `secret(ref)` gives a secret whose value is `test-secret:` and the ref. Nothing is resolved, and no secret source is asked.
- **Isolation:** each test starts with no mock and no recorded call. Module globals are frozen, so one test cannot change what another sees.
- **Nothing reaches outside:**
  - no SSH transport is made;
  - no plugin operation is called, except the Check of `local.read` (§3), which reads a file of the project;
  - `wait_for` returns at once, as if the host answered;
  - there is no state store, no lease and no logbook record.

## 6. Command and output

`sidera course test [PATH...] [--run REGEX] [-p NAME=VALUE]... [-f FLEET] [-v] [--timeout D]`

- A `PATH` is a test file or a directory. A directory means every `*_test.star` under it, outside dot-directories. No `PATH` means the project root.
- `--run` selects tests by a regular expression on `file:test`.
- The output follows `go test`:

```text
ok    web_test.star:test_deploy_installs_then_restarts  (2ms)
FAIL  web_test.star:test_deploy_stops_on_a_failed_install
      web_test.star:14: assert.eq: got [call(service.restart, web1)], want []
2 tests, 1 failed
```

- `-v` adds each operation call and its mocked answer under its test, and `print()` output, which is otherwise shown for failed tests only.
- Exit codes: 0 when all pass, 1 when any fails, 3 on a usage error (no test found, a file that does not load, an unknown operation in `mock.op`).

## 7. How it runs

Each test runs as the main task of its own run, through `Program.Run`, with mode `"test"` and the test function as the entry. The operation path has one switch in `Operation.run`: in test mode, the call goes to the test's mocks and never to the plugin. This mirrors check mode, where Apply is never reached, and a guard returns an internal error if a provider is reached in test mode. The scheduler, the failure policies and the events are those of a run, so a test exercises the same code an apply does. The events go to the test's output only.

## 8. Threat model

- **The code under test** is the operator's own project, trusted as in `course apply`. The step budget and the per-run deadline (`--timeout`, default 1m for a test) bound each test.
- **No outside effect:** test mode has no transport, calls no Apply, calls no Check except that of `local.read` (a file of the project, confined to it by `std`), and resolves no secret, and the guard of §7 enforces it in one place. A test therefore cannot change a host even when its mocks are incomplete: an unmocked call fails.
- **Plugin manifests** are read as in preflight, with `sidera.lock` checked. No operation runs.
- **Output** goes through the redactor as in a run. Test secrets have fake values, so a real secret cannot appear in a test's output.
- **Untrusted input:** none beyond the project's files. The test runner adds no parser of its own: test files are Starlark, and mock answers are checked against the manifests' schemas.

## 9. Acceptance

1. A test file with the two tests of §2 against a course that uses `pkg.package` and `service.restart` gives one `ok` and one `FAIL` with the line of the failed assertion, and exits 1. Fixing the course makes both pass, and the run exits 0.
2. A test that calls an operation it did not mock fails with `no mock for`. A transport that fails the Go test if anything dials proves that nothing is dialled and no plugin call is made.
3. Each builtin of §3 and §4 has a unit test, for both pass and fail. `returns` that breaks the output schema is refused at `mock.op`.
4. A showcase gets a `_test.star` that runs in CI. Since 2026-12-26 the showcases are modules of sidera-module-library, whose CI runs their tests.
5. Coverage of the new code is 80% or more.

## 10. Out of scope

- Coverage of Starlark lines, golden files, table-driven helpers, and parallel tests.
- Mocking builtins (`http.get` of the `std` plugin is an operation, so it can be mocked; `template.render` cannot).
- `course test` on `@git` modules, which come later.

## 11. Questions

1. Should the call order of `mock.calls` be the order of completion (as proposed) or the fleet order? Tasks complete in parallel, so the completion order can vary between runs. Decided: completion order, with `host` on each call. A test that needs an order sorts the calls itself.
2. Should a test file be allowed to mock an operation for all its tests at once (a `setup()` function, or mocks at the top level)? Decided: no. Each test states its mocks, and a shared helper function can install a common set.
