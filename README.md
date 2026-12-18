# quarterback

Agentless automation over SSH, scripted in Starlark.

Quarterback runs programs written in a deterministic, always-terminating Starlark dialect on a controller and acts on hosts through plugins: over SSH with nothing but a POSIX `sh` on the target, or against remote APIs. Loops, fan-out across hosts, batching, failure policies and the data passed between tasks are ordinary, visible constructs in the program, not conventions hidden in YAML.

The design is in [`.specs/quarterback-core-engine.md`](.specs/quarterback-core-engine.md).

## Status

Pre-release (0.0.0): the repository holds the build, the CI and an empty command line with the `version` command only. The engine is not implemented yet.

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
```

## License

MIT; see [LICENSE](LICENSE).
