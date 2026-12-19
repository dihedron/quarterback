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
| B-11 | `HostSet.filter()`, which examples of the spec use | §7, §8 | Found missing while building M7 |
