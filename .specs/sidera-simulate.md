# sidera: `course simulate` (check mode)

Status: **approved** (2026-12-23), with the decisions of §9. The first part of milestone M9 (`sidera-plan.md`). It makes spec §6, "Check mode", real. `course preflight` (static checks), `course test` and Git modules come in specs of their own.

## 1. Purpose

`sidera course simulate COURSE` runs a course without changing anything. Each operation reports what it would do: nothing, a change (with its diff), or "would run, inputs unknown". An operator reads the plan before `course apply`. A reviewer reads it in a pull request. And after an interrupted run with no state store, the plan shows what is left to do (spec §11).

The plan is only as good as the course makes it. Where a value only exists after a change, such as the address of a VM not made yet, it is **Unknown**: the operations that need it are reported, not run, and so is everything downstream of them.

## 2. What runs

The protocol already separates looking from changing: `Check` inspects and changes nothing, `Apply` changes (spec §9). Check mode calls `Check` only. The engine never calls `Apply` in a check run, and this is enforced in one place, the call path of `Operation.run`.

| Operation | In `course apply` | In `course simulate` |
| --- | --- | --- |
| Idempotent, with Check and Apply | Check, then Apply if a change is due | Check: `changed` and `diff` as Check gives them; outputs as Check gives them, with the fields `known_after_apply` Unknown when a change is due |
| Idempotent and fused (`cmd.ensure`, most `file.*`) | Fused Apply | Check, as above. The SDK requires a Check next to every Fused |
| Read-only (`cmd.query`, `local.read`, `lxd.query`, `lxd.info`, `lxd.exec_query`) | Check | Check: a real answer, so the rest of the course works on real data |
| Not idempotent (`cmd.run`, `cmd.sh`, `cmd.raw`, `lxd.exec`, `local.write` without a Check) | Apply | Not sent to the plugin. Reported as *would run*; every output is Unknown |
| `connect` of an endpoint | Connect | Connect: predicting needs the current state (spec §6). Secrets resolve as in an apply |

Any call with an Unknown in its arguments is never sent to the plugin. Its result is `skipped = True`, it is reported as *would run, inputs unknown* with the names of the Unknown arguments, and all its outputs are Unknown.

A preflight finding (`permission`, `missing_tool`, `precondition`) is a warning in check mode, not a failure, because an earlier step of the course may be what provides it (spec §6). The operation's outputs are then Unknown. Every other error fails as in an apply, under the same failure policies.

`_check`, the option that runs one call of an apply in check mode, stays refused: it would bring Unknown values into apply runs, and gets a spec of its own once simulate is in use.

## 3. Unknown values

### 3.1 The value

`Unknown` is a Starlark value of type `unknown`. Each one carries its **origin**: the operation, its host or endpoint, and the output field, such as `lxd.instance(vm1).out.address`. Messages always name the origin.

- Attribute access and indexing on an Unknown give an Unknown with the same origin, as does calling one, so `vm.out.address.strip()` is Unknown too.
- `+`, `*`, `%` and the other arithmetic operators give Unknown when either operand is Unknown.
- A record, list, map or tuple that contains an Unknown stays a container. Only the elements that are Unknown are Unknown. An argument is Unknown when any part of it is.
- `is_known(v)` is `False` when `v` is, or contains, an Unknown, and `True` otherwise. In `course apply` it is always `True`.

### 3.2 Strings

Starlark formats strings without asking the values: `"%s" % u`, `"{}".format(u)` and `str(u)` all call `String()`. (`",".join([u])` is an error: `join` takes strings only; write `",".join([str(u)])`.) So an Unknown's `String()` returns a **marker**: a token unique to the run and to that Unknown, such as `⟨unknown:7f3a…:12⟩`. A string that holds a marker is Unknown, with the origins of the markers it holds. That is how `"https://%s:8443" % vm.out.address` stays Unknown when it reaches an operation, or a secret's reference, or a host made at runtime.

The engine looks for markers in the arguments of every call (§2), in `host(address = ...)`, and in the course's return value. A marker never leaves the controller. If someone forges one, the only effect is that a call is skipped.

### 3.3 Branching

`x in u`, `u < v` and `u == v`, where both are Unknown, and an Unknown as a map key, are errors that name the origin. That is the rule of spec §6.

Starlark cannot fail a truth test (`if u:`, `not u`, `u or x`), `len(u)` or `for x in u`, and it compares values of different types as unequal without asking them (`u == "yes"` is `False`). See §9, Q1, for what the engine does about each.

### 3.4 Hosts and fan-out

A host made with an Unknown address or name is still a host (an Unknown name becomes `unknown-N`). Operations on it are reported, not run, as *would run, host unknown*, `wait_for` on it returns at once, and `is_known(h)` is `False`. A fan-out over such hosts runs their tasks. A fan-out over an Unknown is an error, because the course cannot say how many tasks it would start.

## 4. Command line

```
sidera course simulate [options] COURSE[:ENTRY]
```

The options are those of `course apply`: targets, sources, `-p`, `--forks`, `--timeout`, `--op-timeout`, `-o`, `--dir`. Two exceptions:

- `--accept-new-hostkeys` records nothing in `known_hosts` in a check run. It only lets the run connect.
- `--no-lease` is the default. A check run takes no lease, because it changes nothing, so it does not keep an apply off the hosts. A plan made next to a running apply may be out of date, and the plan's header says the run took no lease.

Exit status: as for `apply` (spec §11). With `--detailed-exitcode` (spec §11), a run that predicts a change or a run exits 2 (§9, Q2).

## 5. Output, events, logbook

- **Human output** says *would change* for `changed`, *would run* for non-idempotent and skipped calls, and *inputs unknown: address (lxd.instance(vm1).out.address)* where it applies. The recap counts the would-change, would-run and unknown calls per host.
- **Events** (`events.schema.json`): `run.start` gains `mode` (`apply` or `check`). `op.end` gains `skipped`, a `reason` (`would_run`, `inputs_unknown`, `host_unknown`, or `preflight` for a call whose Check failed with `permission`, `missing_tool` or `precondition`, which an earlier step may provide: a `warn` says so), a list `unknown` of the input names that were Unknown, and a list of their `origins`. An Unknown output field is written as `{"unknown": "<origin>"}` and never as a marker.
- **Logbook**: a check run is a run, recorded with `mode = check`. `logbook list` shows the mode. `logbook diff` compares a simulate with the apply that followed it, call by call.
- **Durability**: a check run records no steps in the state store and is never resumed. Replay does not apply to it.

## 6. Determinism and termination

Check mode adds no clock, randomness or environment to the language. The markers' token comes from the run's ID, which the engine already has, not from `ctx`. Step budgets and deadlines are the same as in an apply. A course that loops over Unknowns cannot loop longer than its known data, because a fan-out over an Unknown list is an error (§3.4).

## 7. Threat model

| Threat | Mitigation | Residual |
| --- | --- | --- |
| A simulation changes a host or an API | The engine calls `Check` only, from one call site, with a test that fails if `Apply` is reached in check mode. Non-idempotent operations are never sent | A plugin whose `Check` changes things breaks the protocol. `sdktest.Idempotent` gains the assertion: a Check before the first Apply leaves the target as it was. A plugin is trusted code (spec §9) |
| A marker, or a guess, reaches a target as a real value | Every call's arguments, `host()` and the return value are scanned for markers. A call that holds one is never sent | A course can turn a marker into a known value by losing it (`len(s)`, a hash of it): the value is then a guess. Q1 covers branches |
| Secrets in a plan | Check outputs go through the same redactor as in an apply. An Unknown is never a secret's value, because a secret that cannot be resolved fails as in an apply | None beyond spec §10 |
| A plan taken for a promise | The header of the plan and `run.start` say `mode = check`, whether a lease was taken, and the run ID. The recap counts the Unknowns | A plan made next to another run may be out of date |
| A forged marker | It only skips a call. The token is long, per run, and never printed outside markers | None |

## 8. Acceptance

1. The worked example of spec §13, with a fake `openstack` plugin in the tests and with `lxd.instance` in its place in the lab, run with `course simulate` against a fleet where the VM does not exist yet, reports the VM as *would change* and every operation that uses its address as *would run, inputs unknown: address (lxd.instance(...).out.address)*. Nothing changes on any host. The plan's acceptance in `sidera-plan.md` M9.
2. A course that changes nothing reports `0 would change` in simulate. A course whose apply makes N changes reports the same N calls as would-change (the lab's `up` on a built lab, and on a lab with one machine deleted).
3. `sdktest.Idempotent` checks that Check changes nothing. Unit tests for propagation through attributes, indexing, arithmetic, formatting, containers and `is_known`; the branching errors of §3.3; and a check run that never calls `Apply`, against a fake plugin that fails the test if `Apply` is reached.
4. Events validate against the schema, and the logbook shows the mode.
5. A fuzz target for the marker parser, which reads untrusted strings (rule 9).
6. Lab: `course simulate` of each lab's `up` against the built lab reports no change, run on Debian, Rocky and Alpine targets at least.

## 9. Decisions

- **Q1. Truth tests and mixed comparisons on Unknown.** Starlark cannot fail `if u:` or `u == "yes"`. Decided:
  - A truth test, `len()` or loop on an Unknown is recorded on the run with its origin: Starlark gives the value no thread, so neither the task nor the line of the test is known. The next operation call, in any task, fails, and so does the run's end, with *cannot predict past main.star:57: a truth test, len() or loop on lxd.instance(vm1).out.address, unknown until apply; test it with is_known()*, where main.star:57 is that call.
  - A comparison between an Unknown and a known value gives `False` (or `True` for `!=`), which may be a guess. The engine cannot see these comparisons. `course preflight` (the next spec) warns where an operation's output field marked `known_after_apply` is compared.
  - Not chosen: a fork of go.starlark.net with a failing Truth, which would catch everything but must be maintained against upstream.
- **Q2. Exit status for "changes pending".** `simulate` exits 0 when it predicts without failures, as `apply` does. Decided: `--detailed-exitcode`, which spec §11 already defines (exit 2, success with changes), makes it exit 2 when a call would change or would run; off by default.
- **Q3. Lease.** Decided: no lease (§4).
