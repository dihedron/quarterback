<p align="center"><img src="assets/logo/sidereal.svg" width="128" height="128" alt="sidereal: a sidereal dial with a yellow course ending on a white star"></p>

# sidereal

Agentless automation over SSH, scripted in Starlark.

Sidereal (• US /saɪˈdɪr.i.əl/ · UK /saɪˈdɪə.ri.əl/) runs programs written in a deterministic, always-terminating Starlark dialect on a controller and acts on hosts through plugins: over SSH with nothing but a POSIX `sh` on the target, or against remote APIs. Loops, fan-out across hosts, batching, failure policies and the data passed between tasks are ordinary, visible constructs in the program, not conventions hidden in YAML.

The design is in [`.specs/sidereal-core-engine.md`](.specs/sidereal-core-engine.md). [`showcases`](showcases) holds complete courses: the CIS hardening of Ubuntu 24.04 and of Rocky Linux 9, with their scores.

## Status

Version 0.3.1, a preview, for trying sidereal out and commenting on it. Until 1.0.0, the language, the plugin protocol and the configuration may change between releases. The [plan](.specs/sidereal-plan.md) says what comes next.

New in 0.3.1, from rebuilding ligo's lab with courses:

- **Leases**: a run that reaches one machine through two host values (the same runtime host built twice) no longer warns that the lease was not released.

New in 0.3.0, the gaps found rebuilding a whole lab (veho's: an LXD VM, an LXD inside it, a PostgreSQL cluster, Garage, Keycloak, OpenLDAP, Nexus, two OCI registries and a proxy) with courses only:

- **A jump through a host made at run time** (spec §5): `host(jump = h)` takes a Host value, such as a VM a course has just built, besides the name of a fleet host.
- **Templates with secrets**: `template.render` with secrets among its data returns a secret, so a configuration file that holds passwords goes to `file.content(secret_data = ...)` and never shows in events.
- **`file.unpack(host_src = ...)`**: unpacks an archive already on the host, such as one `file.download` brought, and keeps it.
- **`cmd.ensure(env = ..., secret_env = ...)`**: the same environment for the check and the apply, so an idempotent script takes a password without it being an argument.
- **`http.get` and `http.request`**: `ca` trusts a private CA (a file of the project), `user` and `password` (a secret) authenticate, `secret_body` sends a secret body; the Authorization header is dropped on a redirect to another host.

Before upgrading:

- `http.request(body = ...)` takes text, as `file.content(data = ...)` does: write `body = "x"` where 0.2.0 took `body = b"x"`.

New in 0.2.0:

- **Host keys from fleet sources** (spec §5): a fleet plugin may supply each host's public keys, read through a channel other than SSH's, such as a hypervisor's API. They replace `known_hosts` for that host, as `host_key` of `host()` does, so its first connection is checked strictly too; `fleet show` says which plugin supplied them.

Before upgrading:

- Nothing to change: the field is new in the protocol (`host_keys` of `Host`, `sdk.FleetHost.HostKeys`), and fleet plugins built against 0.1.0 keep working without it.

New in 0.1.0:

- **The words of a star journey** (spec §13, Names): a program is a **course**, the hosts are the **fleet**, the run records are the **logbook**. `course apply`, `course preflight`, `fleet show` and `logbook list | show | diff` replace `play run`, `play lint`, `inventory show` and `record list | show | diff`.

Before upgrading:

- Rename `inventory.star` to `fleet.star`, and the setting `inventory:` of `sidereal.yaml` to `fleet:`.
- In programs, write `ctx.fleet` for `ctx.inventory`.
- On the command line, `-f` / `--fleet` replaces `-i` / `--inventory`; `course apply` has no `--check` (check mode will be `course simulate`).
- Events: `inventory.built` is now `fleet.built`, and the key `play` of `run.start` is now `course`. `run_id`, `run.start` and `run.end` keep their names.
- Fleet plugins: `InventorySource` is now `FleetSource` in the protocol, and `sdk.Plugin.Inventory` is now `sdk.Plugin.Fleet`; rebuild them against this SDK. Other plugins keep working.

New in 0.0.3:

- **`local.write`**: writes text to a file of the project, such as the host keys of machines a play has made, for later runs and tools. It stays inside the project, writes atomically, takes no secrets, and replaces a file that differs only with `overwrite = True`.

New in 0.0.2:

- **`host_key` on `host()`**: the play can give a host's public keys, for example those of a machine it has just built; the client then offers only their algorithms, a mismatch is a permanent `unreachable`, and `known_hosts` is neither read nor written for that host.
- **`local.read`**: reads a file of the project as text, such as a cloud-init template; like every operation, a replay returns the recorded content.
- **Plugins**: the first plugin, [sidereal-lxd-plugin](https://github.com/dihedron/sidereal-lxd-plugin) 0.0.1, manages LXD (see Plugins below).

New in 0.0.1:

- **Plays in Starlark**: modules, `inventory.star`, parameters, `play run` and `play lint`; programs always end, and see no clock, randomness or environment except through `ctx`.
- **Scheduling**: parallel, serial, spawn and join, failure policies, limits and deadlines.
- **Inventory**: hosts, groups, host sets with a selection language, inventory plugins, and `inventory show`.
- **Plugins**: a Go SDK with a conformance harness (`pkg/sdk`), plugins pinned by hash in `sidereal.lock`, operations on hosts, on APIs and on the controller.
- **SSH**: strict host keys, keys, certificates, agent and jump hosts, `sudo` and `doas`, atomic file transfer, and a lease that keeps two runs off one host. A target needs `sshd` and a POSIX `sh`, nothing else.
- **Core operations**: `cmd`, `file`, `user`, `pkg`, `service`, `facts`, `conn`, `system` and `http`. A second run changes nothing.
- **Output**: a live view on a terminal, plain and JSON events, run records with `record list`, `show` and `diff`; values marked secret are redacted in logs, events, errors and records.
- **Showcases**: CIS hardening of Ubuntu 24.04 and of Rocky Linux 9, which score 100% in OpenSCAP.
- **Signed releases**: archives for Linux, macOS and Windows, and `.deb`, `.rpm` and `.apk` packages for Linux.

Known limits:

- `host_key` can be set in `fleet.star` and at run time, not in YAML or INI fleets.
- There is no check mode, `course test` or modules from git yet (plan M9).
- The guides are not written yet (plan M10): the specs in `.specs/` and this README are the documentation.
- Only `env:` and `file:` secrets resolve (B-7); fleet plugins cannot set jump hosts or passwords (B-9).
- `file.attrs` has no `recurse` yet (B-14); there is no operation for debconf answers (a `debian` plugin is the plan): `cmd.ensure` with `secret_env` sets them meanwhile.
- On Alpine, changing an existing user needs the `shadow` package (B-15); removing a user with `remove_home = True` may not be safe against another account that races it (B-29).
- Targets are tested on Debian, Ubuntu, AlmaLinux, Rocky Linux, Alpine, openSUSE and Arch Linux, not yet on a BSD (B-10).
- As root, file operations refuse directories that another account can change, such as a home directory: use `_become = "user"` there.

## Verify a release

From 0.0.1 on, [releases](https://github.com/dihedron/sidereal/releases) come with `checksums.txt`, which covers every file, and its signature. Download both next to the file you want, then:

```bash
curl -fsSLO https://raw.githubusercontent.com/dihedron/sidereal/main/packaging/signing-key.asc
gpg --import signing-key.asc
gpg --verify checksums.txt.asc checksums.txt      # "Good signature from sidereal packaging"
sha256sum --check --ignore-missing checksums.txt  # "OK" for your file
```

The `.deb` and `.rpm` packages are also signed themselves, with the same key; `rpm --import signing-key.asc` lets `rpm` check them. The `.apk` packages are covered by the checksums only. [RELEASING.md](RELEASING.md) says how a release is made.

### Plugins

Plugins are released on their own, signed in the same way with keys of their own. The first is [sidereal-lxd-plugin](https://github.com/dihedron/sidereal-lxd-plugin), which manages LXD. Download its archive for your platform from its releases, check it as above with the plugin's `signing-key.asc`, then, in the project:

```bash
tar xzf sidereal-lxd-plugin_0.1.4_Linux_x86_64.tar.gz sidereal-lxd
sidereal plugin install lxd@0.1.4 ./sidereal-lxd   # copies the binary and pins it in sidereal.lock
```

Courses then `load("@op//lxd", "lxd")`.

## Build

```bash
make          # lint, then build for the current platform into dist/
make test     # tests with coverage
make lab      # run against real SSH targets in containers (needs docker)
make lab-vms  # the same on virtual machines (needs LXD, see .specs/sidereal-lab.md)
make help     # every target
```

Building needs Go (the version in `go.mod`), [GoReleaser](https://goreleaser.com) v2 and golangci-lint v2.14.

## Usage

```bash
sidereal version        # one line
sidereal version -v     # the build in detail
sidereal version -u     # ask GitHub whether a newer release exists

sidereal course apply site.star -p env=prod       # run main(ctx) of site.star; site.star:deploy runs deploy(ctx)
sidereal course apply site.star --limit 'group:web' # narrow every selection the course makes
sidereal course apply site.star --accept-new-hostkeys # record the SSH keys of hosts not in known_hosts
sidereal course apply site.star -o plain           # one line per event; human is the default on a terminal, json is for machines
sidereal course preflight site.star                  # load the course and its modules, list its parameters
sidereal fleet show [HOST]                # hosts, groups and merged variables, with their origin
sidereal fleet show -f plugin:NAME        # the hosts a fleet plugin finds; course apply takes it too

sidereal config show                          # settings of sidereal.yaml in force, with their origin

sidereal plugin install NAME@VERSION FILE     # install a plugin's binary and pin it in sidereal.lock
sidereal plugin lock [NAME@VERSION...]        # pin installed plugins for this platform
sidereal plugin list                          # pinned plugins, and whether they can start
sidereal operation list                       # operations of the project's plugins
sidereal operation show cmd.run               # arguments and output of an operation

sidereal logbook list                 # runs recorded in .sidereal/runs, newest first
sidereal logbook show RUN_ID          # a run's events, as it printed them (-o json for JSON Lines)
sidereal logbook diff RUN_A RUN_B     # operations whose outcome differs between two runs

sidereal completion bash             # also zsh, fish, powershell
```

### A course

```python
# site.star
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")

def main(ctx):
    def web(h):
        pkg.package(h, name = "nginx", _become = True)
        conf = file.copy(h, src = "nginx.conf", dest = "/etc/nginx/nginx.conf", _become = True)
        service.service(h, name = "nginx", state = "started", enabled = True, _become = True)
        if conf.changed:
            service.reload(h, name = "nginx", _become = True)
    parallel(ctx.fleet.group("web"), web)
```

A second run changes nothing. `sidereal operation list` names every operation.

### Reaching hosts

Sidereal logs in with the keys in `~/.ssh` or the ssh-agent, as the user named in the fleet, in `sidereal.yaml` or, failing both, the one who runs it. A host must be in `known_hosts`, unless `host_key` gives its keys: a course that makes a machine can read them through the hypervisor (with the LXD plugin, `lxd.file_get` of `/etc/ssh/ssh_host_ed25519_key.pub`) and pass them to `host()`; then only those keys are accepted. Nothing is needed on it but `sshd`, a POSIX `sh` and, to become another user, `sudo` or `doas`.

```python
# fleet.star
group("dmz", jump = "bastion", become_password = secret("env:SUDO_PASSWORD"))
host("bastion", address = "203.0.113.7", user = "ops")
host("web-01", address = "10.0.1.11", user = "deploy", become = "sudo", groups = ["dmz"])
```

```yaml
# sidereal.yaml (optional)
forks: 20
ssh:
  identities: [~/.ssh/deploy]
```

## License

MIT; see [LICENSE](LICENSE).
