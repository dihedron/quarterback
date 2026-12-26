# Declared versions, checked before a run

- **Status:** Approved, 2026-12-26; implemented in 0.12.0
- **Backlog:** B-40
- **Related specs:** `sidera-core-engine.md` §9, `sidera-git-modules.md`, `sidera-module-tools.md`, `sidera-preflight.md`

## 1. Goal

Every part says which versions of the others it works with, and sidera checks all of it before it runs anything. A run with versions that do not fit stops with the full list of what is wrong, and touches no host.

An example of today's gap: version 0.4.1 of the module library needs sidera 0.10.3, and only its README says so. With 0.10.2 the course starts, and can leave the wrong OpenBao unit running.

| Part | Says today | Will also say |
|---|---|---|
| sidera | its version | nothing more |
| plugin | its name and version | the range of sidera versions |
| module, course | nothing; the README does, in prose | the ranges of sidera, of the plugins it uses, and of the repositories it loads modules from |

`sidera.lock` stays as it is: it pins the exact plugins and modules of a project. The ranges say whether those pins fit together; they never choose a version.

## 2. Ranges

An interval between two versions, as in mathematics (since 0.13.0; 0.12.0 had comparisons, `>=` and `<`):

```
[0.10.3,)         0.10.3 and later
[0.10.3,0.12.0)   0.10.3 and later, before 0.12.0
(,0.12.0]         0.12.0 and earlier
[0.10.3,0.10.3]   0.10.3 only
```

- A square bracket includes the version next to it, a round one excludes it. An end without a version is open and takes a round bracket; one of the two has a version.
- Spaces around the versions do not count. The versions have three numbers, as `pkg/semver` reads them. There is one interval, not a list of them, and no `^` or `~`: before 1.0.0 people read them in different ways.
- An empty range, or one that nothing can satisfy, is an error.
- An upper bound is for a version known not to work. Without one, a new release of sidera does not break every module that nobody has touched yet.

## 3. Declarations

### 3.1 Modules and courses

A global next to `TOOLS`, made of literals only, so that it is read without running the module:

```python
REQUIRES = requires(
    sidera = "[0.10.3,)",
    plugins = {"lxd": "[0.4.0,)"},
    modules = {"github.com/dihedron/sidera-module-library": "[0.4.1,0.6.0)"},
)
```

- Each file answers for what it loads itself. A module of the same repository, loaded with `//`, has a declaration of its own.
- `sidera` is required in the entry module of a course, and in each module that another repository loads.
- `plugins` must name each plugin whose namespace the file loads with `@op//`, but for those built in.
- `modules` must name each repository the file loads with `@git//`, unless the ref of the label is not a version, such as a branch or a commit: there is nothing to compare, and `module lock` warns about them.
- What is declared and not loaded is a finding of preflight, so that the lists stay true, but for a plugin that serves secrets: a course refers to those without loading anything.
- What is missing, or not made of literals, stops a run as a range that does not fit does.
- Test files (`*_test.star`) and the `@std//` library need no declaration, as for `TOOLS`.

### 3.2 Plugins

`sdk.Plugin` gains `Sidera`, a range, and the manifest a field for it (`string sidera = 8`). The SDK refuses to serve a plugin without it. The number of the protocol stays: it says whether the two can talk at all.

## 4. The check

One function checks the whole project, on these inputs: the version of sidera, the manifests of the pinned plugins, the modules' declarations and the pins of `sidera.lock`. Nothing is asked of a host or of the network.

| When | What |
|---|---|
| `course apply`, `simulate`, `test`, `preflight` | everything the course loads, before its first operation |
| `module lock`, `plugin install`, `plugin lock` | what the command is about to pin; a pin that does not fit is not written |
| `fleet show`, and a fleet from a plugin | the plugin's range of sidera |

- `module lock` takes a plugin that is not installed yet as a warning, as before, and does not ask the project's own files for what they do not declare yet. `plugin install` and `plugin lock` compare the plugin with sidera only: otherwise a plugin and the module that needs it could not be upgraded one after the other. The plugin goes first.
- Every problem is reported at once, each with who asks, what it asks for, and what there is:

```
versions that do not fit together:
  github.com/dihedron/sidera-module-library:openbao/cluster.star@v0.4.1 needs sidera [0.10.3,): this is 0.10.2
  site.star needs plugin lxd [0.4.0,): sidera.lock has 0.3.0
```

- The error kind is `incompatible`, and the exit status is that of an invalid course.
- A plugin is checked before it gets its settings, which may hold secrets. Today they are sent before its name and version are compared.
- No flag skips the check: a wrong range is corrected where it is declared.
- **Builds without a version:** `go build` gives 0.0.0. Such a sidera passes every range with a warning, or nobody could develop with it. A release always has a version.
- `sidera module show` and `sidera plugin list` print the ranges.

## 5. Two versions of one repository

A project may load a repository at two refs, directly or through another module, and both are used, as today. Each load is checked on its own. sidera does not look for one version that suits all.

## 6. Threat model

| Threat | Mitigation |
|---|---|
| A module or plugin declares a range that is not true | A range is a statement of its author, not a proof. The hashes of the lockfile stay the protection against changed code |
| A declaration runs code, or is made to exhaust the engine | Literals only; at most 256 characters a range; a fuzz target for the parser |
| A plugin that does not fit gets the project's secrets | It is checked before its settings are sent |
| A newer plugin hides its range | An empty range is refused |

## 7. Moving over

sidera is before 1.0.0, so there is no period of grace (rule 8 of `AGENTS.md`). In one release every part must declare:

1. sidera, with the SDK, the check, the manual, and the courses of `test/lab` and `docs/example`;
2. the three plugins, built with the new SDK, each with a new version;
3. the module library.

Between 1 and 2 the new sidera refuses the plugins there are, so the three are released on the same day.

## 8. Acceptance

- Each line of the table in section 4 has a test with a version that fits and one that does not.
- A run that fails the check opens no SSH connection, and a plugin that does not fit receives no `Configure` call.
- The error lists every problem, not the first.
- Preflight reports a plugin or a repository that is loaded and not declared, and one declared and not loaded.
- `make fuzz` covers the ranges; the new code is covered at 80% or more.
