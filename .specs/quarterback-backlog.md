# Quarterback — backlog

Work agreed for after v1. Each item names the spec section that describes it.

| # | Item | Spec | Notes |
| --- | --- | --- | --- |
| B-1 | Durable execution on SQLite: the `dbos` implementation of `Durability`, `play resume` | §12 | Same interface as v1; pure-Go SQLite driver, no cgo |
| B-2 | Durable execution on PostgreSQL | §12 | After B-1; enterprise and HA deployments |
| B-3 | Workload identity with SPIFFE/SPIRE | §15 | Proposal; decide the open question in §14 first |
| B-4 | Windows targets over WinRM | §1 (non-goals) | Transport abstraction leaves room for it |
| B-5 | Trademark check of the name "Quarterback" | §14 | Before any public release |
| B-6 | Lease takeover through `become` | §10, §14 | Only if a sticky `/tmp` proves a problem |
| B-7 | `SecretSource` service in the plugin protocol, with `vault:` and `sops:` as first-party plugins | §4, §9 | Until then, only `env:` and `file:` references resolve |
| B-8 | Distribution of plugins: `plugin install` from a URL or a registry, with signatures | §9 | Today it takes a local file |
| B-9 | `jump`, `password` and `become_password` from inventory plugins | §5, §9 | Today only `inventory.star` sets them |
| B-10 | A BSD target in the lab | §10 | Containers cannot run one: it needs LXD virtual machines or OpenStack |
| B-12 | `system.reboot` against virtual machines in the lab | §6 | With B-10: containers cannot show it |
| B-13 | Commands that survive a lost connection (`cmd.run(detach=True)`) | §6, §14 | Ansible's `async`; a status file that is polled, bounded by `_timeout` |
| B-14 | `recurse` in `file.attrs`; `file.unpack` of an archive that is on the host already | §6 | Until then, `cmd.run` |
| B-15 | Changing a user where there is no `usermod` (BusyBox), versions with pacman | §6 | Today `missing_tool` and `precondition` errors |
| B-16 | `@std//text.star` and the other `@std` modules of the assessment | §3 | Editing text in a program |
