# quarterback

Agentless automation over SSH, scripted in Starlark.

Quarterback runs programs written in a deterministic, always-terminating Starlark dialect on a controller and acts on hosts through plugins: over SSH with nothing but a POSIX `sh` on the target, or against remote APIs. Loops, fan-out across hosts, batching, failure policies and the data passed between tasks are ordinary, visible constructs in the program, not conventions hidden in YAML.

The design is in [`.specs/quarterback-core-engine.md`](.specs/quarterback-core-engine.md).

## Status

Pre-release (0.0.0), being built milestone by milestone ([plan](.specs/quarterback-plan.md)). Done so far: the command line skeleton (`version`, `completion`), secret redaction, the event stream with plain and JSON renderers, run records with the `record` commands, the inventory model with host sets and the selection language, the scheduler (parallel, serial, spawn/join, failure policies, limits, deadlines) behind the durability interface, and the language runtime: Starlark modules, `inventory.star`, parameters, the builtins, `play run`, `play lint` and `inventory show`; and the plugin protocol: a Go SDK with a conformance harness (`pkg/sdk`), plugins pinned by hash in `quarterback.lock`, operations on hosts, APIs and the controller, and inventory plugins.

Known limits: there is no SSH transport yet, so nothing reaches a host (the built-in `cmd.run` fails as unreachable); operations that run in a plugin or against an API work. Plugins cannot be given settings yet, and only `env:` and `file:` secrets resolve.

## Build

```bash
make          # lint, then build for the current platform into dist/
make test     # tests with coverage
make help     # every target
```

Building needs Go (the version in `go.mod`), [GoReleaser](https://goreleaser.com) v2 and golangci-lint v2.14.

## Usage

```bash
quarterback version        # one line
quarterback version -v     # the build in detail
quarterback version -u     # ask GitHub whether a newer release exists

quarterback play run site.star -p env=prod       # run main(ctx) of site.star; site.star:deploy runs deploy(ctx)
quarterback play run site.star --limit 'group:web' # narrow every selection the play makes
quarterback play lint site.star                  # load the play and its modules, list its parameters
quarterback inventory show [HOST]                # hosts, groups and merged variables, with their origin
quarterback inventory show -i plugin:NAME        # the hosts an inventory plugin finds; play run takes it too

quarterback plugin install NAME@VERSION FILE     # install a plugin's binary and pin it in quarterback.lock
quarterback plugin lock [NAME@VERSION...]        # pin installed plugins for this platform
quarterback plugin list                          # pinned plugins, and whether they can start
quarterback operation list                       # operations of the project's plugins
quarterback operation show cmd.run               # arguments and output of an operation

quarterback record list                 # runs recorded in .quarterback/runs, newest first
quarterback record show RUN_ID          # a run's events, as it printed them (-o json for JSON Lines)
quarterback record diff RUN_A RUN_B     # operations whose outcome differs between two runs

quarterback completion bash             # also zsh, fish, powershell
```

## License

MIT; see [LICENSE](LICENSE).
