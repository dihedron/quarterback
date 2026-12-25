# Secret sources: plugins that resolve secrets (`vault:`, `sops:`)

- **Status:** Implemented in 0.10.0 (part 1: §2 to §4); part 2 (§5) in sidera-vault-plugin 0.1.0; part 3 (§6) in sidera-sops-plugin 0.1.0
- **Backlog:** B-7
- **Spec sections:** core engine §4 (Secrets), §9 (plugin protocol); `sidera-preflight.md`

## 1. Goal

Today a course can only refer to secrets in the environment (`env:NAME`) or in a file of the project (`file:path`). Teams keep their secrets in Vault or OpenBao, or in SOPS-encrypted files committed next to the code. A course should be able to write:

```python
pw = secret("vault:kv/db#password")
key = secret("sops:secrets/prod.yaml#tls.key")
```

Nothing else about secrets changes:
- a reference is resolved only when it is sent to a field typed `secret`;
- the value is registered with the redactor before anything uses it;
- it never appears in an event, a log line, an error, the logbook or a run's state;
- an operation plugin only receives resolved values, in the `secrets` map.

What is new is **who reads the value**. It is a plugin that declares it serves the backend and implements a new gRPC service, `SecretSource`. The engine calls it, so an operation plugin still never talks to a secret store on another plugin's behalf.

The work has three parts, released apart:
1. **sidera:** the protocol, the engine, the SDK and the conformance harness. Release 0.10.0.
2. **`sidera-vault-plugin`:** the backend `vault`, for Vault and OpenBao. Its own repository and release, as `sidera-lxd-plugin` has.
3. **`sidera-sops-plugin`:** the backend `sops`, for SOPS files encrypted with age.

## 2. The protocol

### 2.1 Manifest

`Manifest` gains one field:

```proto
repeated string secret_backends = 7; // the backends this plugin resolves, such as "vault"
```

- A backend name matches `^[a-z][a-z0-9]{0,15}$`. `env` and `file` are refused, because they are built in.
- Among the plugins pinned in `sidera.lock`, a backend is served by exactly one. A second plugin declaring it fails at startup, as two plugins exporting one namespace do.
- `sidera plugin list` prints the backends of each plugin.

### 2.2 The `SecretSource` service

A plugin that declares backends implements:

```proto
service SecretSource {
  rpc Resolve(ResolveRequest) returns (ResolveResponse);
  rpc Release(ReleaseRequest) returns (ReleaseResponse);
}

message ResolveRequest {
  string backend = 1;  // one of the manifest's secret_backends
  string location = 2; // the reference after "backend:"
  string run_id = 3;
}

message ResolveResponse {
  bytes value = 1;
  string lease = 2;       // an opaque handle the plugin can release; empty: nothing to release
  int64 ttl_seconds = 3;  // how long the value is good for, 0 if not known; informational
}

message ReleaseRequest { repeated string leases = 1; }
message ReleaseResponse {}
```

- **Errors** are the protocol's usual errors, with a kind:
  - `not_found`: no such path or field;
  - `permission`: the store refused the credentials;
  - `unavailable`: the store did not answer;
  - `invalid_argument`: the location is malformed.
  The text of an error must not hold the value; the engine passes it through the redactor all the same.
- **Release** is called once per run, at its end (success, failure, cancellation, or `SIGTERM`), with every lease the run's resolutions returned. It is called with a fresh context of 30 seconds. A failure is a `warn` event naming the backend and the number of leases, never a lease or a value. A plugin must accept a lease it already released.
- **Compatibility.** The protocol stays at version 1. A plugin built with an older SDK declares no backends, and keeps working unrebuilt.

## 3. The engine

### 3.1 References

- `secret.Parse` accepts any backend that matches the pattern of §2.1. A location is 1 to 1024 bytes, with no NUL and no newline.
- `env:` and `file:` keep their checks. The fixed list `Backends` goes.
- A reference to a backend that no pinned plugin serves is an error when it is resolved:
  `secret vault:kv/db#password: no plugin in sidera.lock resolves "vault"; install one that does, such as sidera-vault-plugin`.
- `course preflight` reports the same error for a literal `secret("...")`, with no run and no store.

### 3.2 Resolution

- **One resolver for every caller.** The engine has one `Resolver` for all callers: operation arguments, endpoints, fleet variables, `become_password`, plugin settings, and `template.render` and `yaml.encode` results. It answers `env:` and `file:` itself, and sends every other backend to its plugin's `Resolve`.
- **Once per run.** Each reference is resolved at most once per run: the value is cached in memory, keyed by the reference, for the run's lifetime.
  - Two operations that use `vault:database/creds/app#username` and `#password` get the same credentials.
  - A dynamic secret is leased once, not once per host.
  - The cache is never written anywhere, and it is dropped when the run ends.
- **Concurrency.** Concurrent tasks asking for the same reference wait for one call (single flight).
- **Size.** A value is at most 64 KiB, as a `file:` secret is. A bigger one is an error.
- **Timeout.** A resolution counts against the operation's timeout, and is cancelled with the run.
- **Settings.** The settings of a secret-source plugin may hold secrets from `env:` and `file:` only. A reference to a plugin backend there is refused at startup: `plugins.vault.token: a secret source's settings take env: and file: secrets only`. So no source depends on another source, and none on itself.
- **Modes.** In `course simulate`, secrets are resolved as in an apply, because Check scriptlets may need them, and released at the end. In `course test`, the fake resolver of today answers every backend, and no plugin is started.
- **Durability.** Durable runs (B-1) never record a value. A resumed run resolves its references again.

### 3.3 Messages

The engine's events name the reference and the backend, never the value:
- `secret.resolve` at debug level, with `backend`, `ref` and `ms`;
- failures through the operation's error, as now.

## 4. The SDK and the conformance harness

- **The SDK.** `sdk.Plugin` gains a field, `Secrets SecretSource`, next to `Fleet`:

  ```go
  type SecretSource interface {
      Backends() []string
      Resolve(ctx context.Context, backend, location string) (value []byte, lease string, err error)
      Release(ctx context.Context, leases []string) error
  }
  ```

  The SDK fills the manifest's `secret_backends` from `Backends()`, checks the names, registers the service, and maps `sdk.Error` kinds to the protocol's errors.
- **The harness.** `pkg/sdk/sdktest` gains `SecretSource(t, plugin, cases)`. It checks that:
  - each case resolves to its expected value;
  - a value never appears in an error, a log or an event of the plugin;
  - `Release` of the same lease twice succeeds;
  - an unknown backend gives `invalid_argument`.

## 5. `sidera-vault-plugin`: the backend `vault`

Vault and OpenBao have the same API, so one plugin serves both.

### 5.1 Settings, in `sidera.yaml` (`plugins.vault`)

| Setting | Type | Meaning |
| --- | --- | --- |
| `address` | string | `https://` URL of the server. Plain `http` is refused |
| `ca`, `ca_pem` | project file, or secret text | The CA to trust, instead of the system's |
| `namespace` | string | The namespace (Vault Enterprise, OpenBao namespaces), optional |
| `token` | secret | A token. One of `token` or `approle` is required |
| `approle` | `{mount, role_id, secret_id}`, with `secret_id` a secret | AppRole login, once per run. The token it gives is revoked when the plugin shuts down |

### 5.2 Locations: `PATH#FIELD`

- `PATH` is the path that `vault read` takes, without `/v1/`.
- **KV version 2.** On a KV version 2 mount, the plugin inserts `data/` itself, as `vault kv get` does: `kv/db` reads `kv/data/db`. It finds the mount's version once per run (`sys/internal/ui/mounts/PATH`).
- **The field.**
  - `#FIELD` names a top-level field of the data, and is required.
  - A string field is the value as it is; any other field is its JSON.
  - A missing field is `not_found` and names the field.
- **Dynamic secrets.** A read that returns a lease, such as `database/creds/app`, gives that lease. Every field of one path comes from one read per run: the plugin caches the reads by path, so `#username` and `#password` match.
- **Release** revokes the leases (`sys/leases/revoke`).
- **Requests.** Each request has a 30-second deadline, and its context is cancelled with the run. TLS 1.2 or later.

### 5.3 Tests

- `sdktest.SecretSource` against an OpenBao dev server in a container, run in CI: KV versions 1 and 2, a missing field, a bad token, AppRole, a dynamic secret (the `database` engine against a PostgreSQL container), and revocation.
- The library's lab already runs OpenBao: its `verify` step reads a KV secret back through `vault:`, with a project of its own (`lab/vault`), because every plugin pinned in a project starts, with its settings, on each command there.

## 6. `sidera-sops-plugin`: the backend `sops`

### 6.1 Settings, in `sidera.yaml` (`plugins.sops`)

| Setting | Type | Meaning |
| --- | --- | --- |
| `age_identity` | secret | The age identities, the text of a `keys.txt`, from `env:` or `file:` |

### 6.2 Locations: `FILE#KEY.PATH`

- `FILE` is a file of the project. A path outside it, an absolute path, or one through a symlink that leaves it, is refused.
- `KEY.PATH` is dotted keys, with `[n]` for list items, such as `db.users[0].password`.
- The format comes from the extension: YAML, JSON, `.env` or INI, as `sops` reads them.
- Each file is decrypted once per run, with its MAC checked, by the `sops` library, with the identities of the settings only. (Its `decrypt` package would also look for keys in the environment and the home directory, and would try a file's PGP and KMS keys.) The decrypted tree is kept in memory only. There is no lease.
- **Only age.** Version 0.1.0 decrypts with age only. PGP needs a `gpg-agent`, and cloud KMS needs credentials that a plugin with an empty environment does not have; they wait for a spec of their own.

### 6.3 Tests

`sdktest.SecretSource` on files encrypted in the test with a throwaway age key: YAML, JSON and `.env`, nested keys and list items, a tampered file (its MAC fails), a missing key, and a path outside the project.

## 7. Threat model

| Threat | Answer |
| --- | --- |
| A plugin that is not the one pinned reads or returns secrets | Only plugins pinned by hash in `sidera.lock` start (§9). A backend is served by exactly one of them |
| An operation plugin asks a secret store directly, through a course's arguments | It cannot. A course passes references, the engine resolves them, and a plugin gets values only in fields typed `secret`, as now |
| A secret source's own credentials leak | They come from `env:` or `file:` in its settings, are registered with the redactor, and reach only that plugin's `Configure`. The plugin starts with an empty environment |
| A value leaks through an error, a log or an event of the plugin | The engine registers the value before returning it, and passes every message of the plugin through the redactor. The SDK harness fails a plugin that puts a value in an error |
| Dynamic credentials outlive the run | Leases are released at the end of every run, including failed and cancelled ones; tokens from AppRole are revoked at shutdown. A killed controller (`SIGKILL`) cannot release: the store's TTL is the backstop, and the manual says to keep TTLs short |
| A course reads a value into a string, a log or a return value | It cannot. A `Secret` cannot become a string (§4), whatever its backend |
| A slow or hung store stalls the run | Resolution counts against the operation's timeout and is cancelled with the run. The plugin's requests have 30-second deadlines |
| Many hosts multiply reads and leases | The per-run cache gives one resolution, and one lease, per reference |
| A SOPS file outside the project is read through `../` or a symlink | Refused: the file must resolve inside the project root |
| A tampered SOPS file gives altered values | The MAC is checked before any value is returned |
| A man in the middle between the plugin and Vault | `https` only, TLS 1.2 or later, and the system's CAs or the configured CA |
| Values left on disk | No cache, file or record holds a value; the decrypted SOPS tree and Vault responses live in the plugin's memory, for the run |

## 8. Documentation

- **Manual.**
  - The secrets chapter (`24-secrets.adoc`): sources, the two plugins, their settings and locations, the per-run cache, leases, TTLs.
  - Plugin development part: writing a secret source.
- **Core spec.** §4 Secrets and §9's table of services.
- **Preflight spec.** The finding for a backend with no plugin.
- **The plugins.** Each plugin's README and manual, set by aldvs in the `sidera` theme, as the LXD plugin's.

## 9. Out of scope

- Writing secrets back to a store (a `vault.kv` operation is a separate operation plugin, not a source).
- PGP and cloud KMS for SOPS.
- Renewing leases during a long run.
- Vault's other auth methods (JWT, Kubernetes, TLS certificates).
- SSH certificates from Vault (B-26).
- A secret as part of a text, outside `template.render` (B-20).
