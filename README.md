# sidereal

Agentless automation over SSH, scripted in Starlark.

Sidereal runs programs written in a deterministic, always-terminating Starlark dialect on a controller and acts on hosts through plugins: over SSH with nothing but a POSIX `sh` on the target, or against remote APIs. Loops, fan-out across hosts, batching, failure policies and the data passed between tasks are ordinary, visible constructs in the program, not conventions hidden in YAML.

The design is in [`.specs/sidereal-core-engine.md`](.specs/sidereal-core-engine.md). [`showcases`](showcases) holds complete plays: the CIS hardening of Ubuntu 24.04 and of Rocky Linux 9, with their scores.

## Status

Pre-release (0.0.0), being built milestone by milestone ([plan](.specs/sidereal-plan.md)). Done so far: the command line skeleton (`version`, `completion`), secret redaction, the event stream with human, plain and JSON renderers, run records with the `record` commands, the inventory model with host sets and the selection language, the scheduler (parallel, serial, spawn/join, failure policies, limits, deadlines) behind the durability interface, and the language runtime: Starlark modules, `inventory.star`, parameters, the builtins, `play run`, `play lint` and `inventory show`; and the plugin protocol: a Go SDK with a conformance harness (`pkg/sdk`), plugins pinned by hash in `sidereal.lock`, operations on hosts, APIs and the controller, and inventory plugins; and remote execution: SSH with strict host keys, keys, certificates, agent and jump hosts, `sudo` and `doas`, atomic file transfer, a lease that keeps two runs off one host, and `sidereal.yaml`; and the core operations (`cmd`, `file`, `user`, `pkg`, `service`, `facts`, `conn`, `system`, `http`), with a live view of the run on a terminal.

Known limits: there is no check mode yet (plan M9); on Alpine, changing an existing user needs the `shadow` package (B-15); only `env:` and `file:` secrets resolve (backlog B-7); inventory plugins cannot set jump hosts or passwords (B-9); targets are tested on Debian, Ubuntu, AlmaLinux, Rocky Linux, Alpine, openSUSE and Arch Linux, not yet on a BSD (B-10).

## Verify a release

From 0.1.0 on, [releases](https://github.com/dihedron/sidereal/releases) come with `checksums.txt`, which covers every file, and its signature. Download both next to the file you want, then:

```bash
curl -fsSLO https://raw.githubusercontent.com/dihedron/sidereal/main/packaging/signing-key.asc
gpg --import signing-key.asc
gpg --verify checksums.txt.asc checksums.txt      # "Good signature from sidereal packaging"
sha256sum --check --ignore-missing checksums.txt  # "OK" for your file
```

The `.deb` and `.rpm` packages are also signed themselves, with the same key; `rpm --import signing-key.asc` lets `rpm` check them. The `.apk` packages are covered by the checksums only. [RELEASING.md](RELEASING.md) says how a release is made.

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

sidereal play run site.star -p env=prod       # run main(ctx) of site.star; site.star:deploy runs deploy(ctx)
sidereal play run site.star --limit 'group:web' # narrow every selection the play makes
sidereal play run site.star --accept-new-hostkeys # record the SSH keys of hosts not in known_hosts
sidereal play run site.star -o plain           # one line per event; human is the default on a terminal, json is for machines
sidereal play lint site.star                  # load the play and its modules, list its parameters
sidereal inventory show [HOST]                # hosts, groups and merged variables, with their origin
sidereal inventory show -i plugin:NAME        # the hosts an inventory plugin finds; play run takes it too

sidereal config show                          # settings of sidereal.yaml in force, with their origin

sidereal plugin install NAME@VERSION FILE     # install a plugin's binary and pin it in sidereal.lock
sidereal plugin lock [NAME@VERSION...]        # pin installed plugins for this platform
sidereal plugin list                          # pinned plugins, and whether they can start
sidereal operation list                       # operations of the project's plugins
sidereal operation show cmd.run               # arguments and output of an operation

sidereal record list                 # runs recorded in .sidereal/runs, newest first
sidereal record show RUN_ID          # a run's events, as it printed them (-o json for JSON Lines)
sidereal record diff RUN_A RUN_B     # operations whose outcome differs between two runs

sidereal completion bash             # also zsh, fish, powershell
```

### A play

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
    parallel(ctx.inventory.group("web"), web)
```

A second run changes nothing. `sidereal operation list` names every operation.

### Reaching hosts

Sidereal logs in with the keys in `~/.ssh` or the ssh-agent, as the user named in the inventory, in `sidereal.yaml` or, failing both, the one who runs it. A host must be in `known_hosts`. Nothing is needed on it but `sshd`, a POSIX `sh` and, to become another user, `sudo` or `doas`.

```python
# inventory.star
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
