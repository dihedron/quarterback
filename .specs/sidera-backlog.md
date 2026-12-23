# Sidera — backlog

Work agreed for after v1. Each item names the spec section that describes it.

| # | Item | Spec | Notes |
| --- | --- | --- | --- |
| B-1 | Durable execution on SQLite: the `dbos` implementation of `Durability`, `course resume` | §12 | Same interface as v1; pure-Go SQLite driver, no cgo. Request masked parameters again and resolve references afresh (§12). |
| B-2 | Durable execution on PostgreSQL | §12 | After B-1; enterprise and HA deployments |
| B-3 | Workload identity with SPIFFE/SPIRE | §15 | Proposal; decide the open question in §14 first |
| B-4 | Windows targets over WinRM | §1 (non-goals) | Transport abstraction leaves room for it |
| B-5 | Trademark check of the name "Sidera" | §14 | Before any public release |
| B-6 | Lease takeover through `become` | §10, §14 | Only if a sticky `/tmp` proves a problem |
| B-7 | `SecretSource` service in the plugin protocol, with `vault:` and `sops:` as first-party plugins | §4, §9 | Until then, only `env:` and `file:` references resolve |
| B-8 | Distribution of plugins: `plugin install` from a URL or a registry, with signatures | §9 | Today it takes a local file |
| B-9 | `jump`, `password` and `become_password` from fleet plugins | §5, §9 | Today only `fleet.star` sets them |
| B-10 | A BSD target in the lab | §10 | The lab of virtual machines (`sidera-lab.md`) has no BSD image yet |
| B-13 | Commands that survive a lost connection (`cmd.run(detach=True)`) | §6, §14 | Ansible's `async`; a status file that is polled, bounded by `_timeout` |
| B-14 | `recurse` in `file.attrs` | §6 | Until then, `cmd.run` |
| B-15 | Changing a user where there is no `usermod` (BusyBox), versions with pacman | §6 | Today a preflight refuses, names the package to install and changes nothing |
| B-16 | `@std//text.star` and the other `@std` modules of the assessment | §3 | Editing text in a program |
| B-17 | An `lxd` plugin: projects, networks, pools, instances, snapshots ([spec](sidera-lxd-plugin.md)) | §9 | Replaces `test/lab/lab.sh`, then the lab scripts of ligo and veho (`sidera-lab.md` §5) |
| B-18 | A default for `_become` over a part of a program | §6, §8 | The CIS course writes it 80 times; it must stay visible in the program |
| B-19 | `validate` in `file.content` and `file.copy`: a command that judges the new file before it replaces the old one | §6 | `visudo -cf`, `sshd -t -f`, `nft -c -f`: a bad file can lock everybody out |
| B-20 | A secret as part of a text, in `template.render` | §4 | The result would be a secret too |
| B-21 | `masked` in `service.service`, lists of packages in `pkg.package`, mount options in `facts.gather` | §6 | Found by the CIS courses |
| B-23 | Showcase: a k3s cluster, after `k3s-ansible` | §3, §6 | Next, after the CIS course for Rocky Linux 9. One node gives a token to the others: secrets between hosts, order between groups |
| B-24 | Showcase: PostgreSQL, after the role `geerlingguy.postgresql` | §3, §6 | Next, after B-23. Databases, users and settings that differ by distribution; it shows what a `postgresql` plugin would need |
| B-25 | Richer templates: the functions of Sprig in `template.render`, and more for managing systems (shell and INI quoting, networks and addresses, sizes, sorted maps, YAML and TOML output), and `template.render(src = ...)` for templates in files of the project, as scripts have | §3 | What Jinja gives to Ansible, on Go's `text/template`. Left out, because a program sees no clock, randomness or environment: `now`, `rand*`, `uuidv4`, `gen*`, `env`, `expandenv`, `getHostByName`. Limits on output size and steps stay. Goes with B-20 |
| B-26 | Short-lived SSH certificates from Vault or OpenBao, for a key made in memory for each run; the controller logs in to them with a SPIFFE SVID where SPIRE is there, else with a token or AppRole | §4, §10, §15 | Configured in `sidera.yaml`, by host or group; key files and the agent stay. `sshd` does not accept an SVID itself, so it buys the certificate. A certificate has to outlive reconnections and restarts of the host, or be renewed. The signed mode only: one-time passwords need a helper on the target. Needs a threat model; related to B-3 and B-7 |
| B-27 | Black-box comparison of the core operations with Ansible's: the same cases through both on the machines of the lab, then compare the state of the host, what counts as a change, and the second run | §6 | Finds the edge cases the scriptlets miss. Cases come from documentation, POSIX and fuzzing. The modules and tests of `ansible-core` are GPLv3 or later: nobody who writes our code reads or translates them, so that sidera stays under MIT. Ansible runs from `test/`, and is never shipped |
| B-28 | Scripts with CRLF line endings, as a Windows checkout makes them: `cmd.sh`, `cmd.query` and `cmd.ensure` turn CRLF into LF in a file given with `src`, and `course preflight` warns about it | §6, §13 | `sh` fails on them with errors that do not name the cause. Only the ends of lines change: a carriage return elsewhere stays, and so do the files of `file.copy`, whose bytes belong to the user. The hash in the run events is the one of the script as sent. This repository is covered by its `.gitattributes`; projects of others are not |
| B-29 | `user.user` with `remove_home = True` where `deluser` is the one of BusyBox | §6, §10 | Its removal of the home directory probably has the race that `file.absent` closes for BusyBox: take the directory over first, unless it is a directory of the system such as `/` or `/var` |
| B-30 | The guides of the LXD plugin (Setup, Operator's, Architecture and Design) as PDF in its releases, built from Markdown in its release workflow | rule 12 | Release 0.0.1 of the plugin is a test release without them, as 0.0.1 of sidera was. Goes with the guides of M10, with the same build |
| B-31 | Modules from an artifact repository (Nexus Repository OSS or Pro, a raw or Maven repository), next to Git: a second `module.Fetcher`, with labels and lock pins of its own (a version and a digest instead of a ref and a commit) | sidera-git-modules.md §4, §5, §10.1 | `internal/module` already reaches sources through the `Fetcher` interface; `Git` is its one implementation. The tree hash, the cache, vendoring and the checks before a load stay as they are. Credentials stay out of sidera, as for Git: a netrc or a credential helper |
