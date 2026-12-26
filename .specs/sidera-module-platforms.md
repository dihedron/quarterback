# Library modules on several operating systems

- **Status:** Approved (2026-12-26)
- **Backlog:** B-39 (B-10 for the BSD part)
- **Code:** `sidera-module-library`, except section 6, which is in the engine
- **Related specs:** `sidera-module-tools.md` (`TOOLS`), `sidera-git-modules.md` §10 (the library), `sidera-lab.md`

## 1. Goal

One course deploys the same software on any mix of supported systems: an OpenBao cluster on three Rocky hosts, on five hosts of four distributions, and later on five BSD hosts. The course does not say which system a host runs: the module asks each host and adapts.

Modules in scope: `openbao`, `iam` (OpenLDAP and Keycloak), `patroni` (not on Alpine: 3.7), and `kafka`, which does not exist yet and is written for several systems from the start.

| Family (`facts` `os.family`) | Systems tested | Init | Packages |
|---|---|---|---|
| `debian` | Ubuntu 24.04, Debian 12 | systemd | apt |
| `redhat` | Rocky Linux 9, AlmaLinux 9, SELinux enforcing | systemd | dnf |
| `alpine` | Alpine 3.23 | OpenRC | apk |
| `freebsd` | second stage (section 6) | rc.d | pkg |

Not goals: `patroni` on Alpine; the `cis` modules, each written for one system by nature; opening ports in a host's firewall, which stays the course's job; processors other than amd64 and arm64.

## 2. What ties the modules to Debian today

| Module | Tied by |
|---|---|
| `openbao` | the `.deb`, installed with `apt-get` and checked with `dpkg-query`; the user and the systemd unit come from that package; `linux_amd64` is fixed |
| `iam/openldap.star` | `debconf` preseeding; `/etc/default/slapd`; `/etc/ldap`; the group `openldap`; `systemctl restart` |
| `iam/keycloak.star` | the package name `openjdk-21-jre-headless`; the systemd unit; `/usr/sbin/nologin` |
| `patroni` | the PGDG repository for apt and its codename; `postgresql-common`; the paths `/usr/lib/postgresql` and `/var/lib/postgresql`; the locale of each host (3.7); etcd's `linux-amd64` archive |
| all | `daemon_reload = True`, which `service.service` refuses on a host without systemd |

The engine's own operations (`pkg`, `service`, `user`, `file`) already work on the three Linux families.

## 3. Design

### 3.1 `lib/platform.star`

One module of the library holds every difference that more than one module needs. The others ask it, and never test `os.id` themselves.

```python
load("//lib/platform.star", "platforms", "daemon")

ps = platforms(hosts, supported = ["debian", "redhat", "alpine"])
p = ps[h.name]   # family, os_id, version, kernel, arch, init, nologin
```

- `platforms` gathers `facts` from all hosts, and fails before anything changes if one of them is not supported. The message names every such host and its system. A cluster is never left half installed because its last host runs something else.
- `arch` is translated once from `uname -m` to the names of releases: `x86_64` and `amd64` to `amd64`, `aarch64` and `arm64` to `arm64`.
- `daemon(h, p, name, ...)` writes the service definition for the host's init system: a systemd unit, or an OpenRC script with `supervise-daemon`, from templates in `lib/templates/`. It takes the command, the user, the environment file, the directories and the limit of open files, and it returns whether something changed. `daemon_reload` is passed only on systemd.
- What differs for one module only (package names, OpenLDAP's paths) is a table by family in that module.

Nothing is remembered between calls: the platform is a value the module passes on (core spec §8).

### 3.2 `TOOLS`

`required` is looked for on every host a module touches, so a tool of one family (`apt-get`, `systemctl`, `rc-service`) moves to `optional`, or goes away in favour of an operation. `provides.packages` lists the names of all families. `course preflight` keeps checking both.

### 3.3 OpenBao

Every system gets the binary of the release's `tar.gz`, for its kernel and processor, checked against the published checksums. The module makes the user, the directories and the service.

- All members run the same version, which the distributions' packages do not give: on 2026-12-26 the release is 2.7.4, EPEL 9 has 2.6.6 and Alpine 3.23 has 2.5.4.
- One path for all systems, and the one the BSDs need: OpenBao publishes `tar.gz` files for FreeBSD, NetBSD and OpenBSD, and no packages for them.
- The binary goes to `/usr/local/bin`, where SELinux's policy expects executables.
- A host installed from the `.deb` by an earlier version of the module is refused with a message that says what to remove. There is no migration (AGENTS rule 8).

### 3.4 OpenLDAP

| Family | Packages | User | Configuration |
|---|---|---|---|
| `debian` | `slapd`, `ldap-utils` | `openldap` | `/etc/ldap` |
| `redhat` | `openldap-servers` (from EPEL), `openldap-clients` | `ldap` | `/etc/openldap` |
| `alpine` | `openldap`, `openldap-back-mdb`, `openldap-clients` | `ldap` | `/etc/openldap` |

The module stops relying on what each package configures. It renders one `slapd.conf`, and runs slapd with it from a service of its own, `iam-openldap`, on a database directory of its own; the package's service stays off. All systems then have the same directory. The administrator's password is in its entry, as a hash that slapd makes; root of the host administers the directory through `ldapi:///`. A host whose package already holds a directory is refused.

Changed while building it: the first design loaded `cn=config` with `slapadd`. A plain file is compared and replaced as any other, so a changed setting needs no code of its own. OpenLDAP calls `slapd.conf` deprecated, and 2.6 supports it fully; if a later version drops it, `slaptest` converts it.

Where a distribution confines slapd (SELinux on RHEL-like systems, AppArmor on Ubuntu), systemd's own isolation is left off for it: `NoNewPrivileges` keeps slapd out of its SELinux domain, and a private view of the file system hides the log from AppArmor. The lab found both.

RHEL-like systems do not ship an OpenLDAP server, so the module enables EPEL there, only with `epel = True` in its settings: adding a repository is the caller's decision.

### 3.5 Keycloak

The release archive is the same everywhere. What differs is the Java package (`openjdk-21-jre-headless`, `java-21-openjdk-headless`, `openjdk21-jre-headless`), the service, and `bash` on Alpine if Keycloak's scripts need it. Debian 12 has no Java 21 and is refused for Keycloak, before any change.

### 3.6 Kafka

A new module for three or five hosts, in KRaft mode (no ZooKeeper), each host both broker and controller, from Apache's release archive on Java 21, or on Java 17 on Debian 12, which has no Java 21; Kafka supports both.

- `cluster(hosts, settings(...))`, with the same shape as `openbao`: `ca`, `certs` and `keys` by host name.
- TLS between members and for clients, with client certificates required (mutual TLS) and no plaintext listener. SASL and ACLs are left for later: whoever holds a certificate of the CA has every right, so Kafka gets a CA of its own.
- The caller gives the version and the archive's SHA-256, as for Keycloak: Apache publishes SHA-512 only, which `file.download` does not check.
- The cluster ID is a setting, so that every member formats its storage with the same one. Storage is formatted once and never again.
- `topic(h, name, partitions, replication)` creates a topic once. `ready(hosts)` succeeds when all the controllers are in the quorum and no partition is under-replicated.

### 3.7 Patroni

Debian and RHEL-like hosts, mixed or not. Alpine is refused, before any change, because PostgreSQL's own repository (PGDG) has no packages for it; the manual and the README say so.

| Family | Repository | Packages | Binaries | Data |
|---|---|---|---|---|
| `debian` | PGDG apt | `postgresql-17`, `patroni`, `python3-psycopg2` | `/usr/lib/postgresql/17/bin` | `/var/lib/postgresql/17` |
| `redhat` | PGDG yum; nothing needs EPEL | `postgresql17-server`, `postgresql17-contrib`, `patroni`, `patroni-etcd` | `/usr/pgsql-17/bin` | `/var/lib/pgsql/17` |

- **Sorting.** Replicas copy the primary's files byte for byte, indexes included. The order of text comes from each host's C library, and it differs between versions of glibc. With a locale such as `en_US.UTF-8`, a replica on another distribution would therefore search its indexes in the wrong order: wrong answers and broken unique constraints, with no error. The module makes the cluster with an order that no C library decides: PostgreSQL's builtin provider with `C.UTF-8` from version 17, and the locale `C` before. This is so on every cluster, mixed or not. A column that needs the order of a language can use an ICU collation only where every member has the same version of ICU; the manual says so.
- **Existing clusters.** `initdb` runs once, so a cluster made earlier keeps its locale. The module refuses to add a host to a cluster whose databases use a `libc` order other than `C` when its hosts are not all of the same system and version.
- **If mixing proves unsafe.** The lab decided on 2026-12-26 that it is safe (section 5, item 4), so this was not needed: a mixed cluster sorted alike on every member and `amcheck` found no fault, while PostgreSQL itself reported the collations of glibc and ICU as different there. If a mixed cluster cannot be made safe, the module refuses hosts that are not all of the same system and version, and supports clusters of one system, on every supported system but Alpine. The manual and the README then say so.
- **Versions.** All members run the same major version of PostgreSQL. Minor versions may differ for a while, as during an update.
- **The signing key** of the yum repository is another one than apt's. Its fingerprint is pinned in the module too, one for each processor. The packages are checked against it, and the metadata is not: dnf would ask to import the key for it again whenever its cache is empty.
- **BSD.** FreeBSD has ports of PostgreSQL 17 and etcd, but no port of Patroni was found on 2026-12-26, and etcd publishes no BSD binaries. It is possible, and is decided after `openbao` runs there.

## 4. Threat model

| ID | Threat | Mitigation |
|---|---|---|
| **T-PLAT-01** | A tampered archive replaces a package that the package manager would have verified | The archive's SHA-256 is checked before it is unpacked: OpenBao's against the checksums of its release over HTTPS, as today; Keycloak's and Kafka's against the caller's. OpenBao signs its checksums, but verifying that needs a pinned key and `gpg`: noted as a limit. |
| **T-PLAT-02** | A host lies about its system, to receive another configuration | The answer only selects one of the fixed tables of the module. It is never used as part of a command or a path. |
| **T-PLAT-03** | A service definition written by the module is weaker than the package's | The units keep the package's hardening (`NoNewPrivileges`, `ProtectSystem`, no core dumps), but for a program that SELinux or AppArmor confines (3.4). OpenRC has fewer means: a user of its own and file modes; the manual says so. |
| **T-PLAT-04** | SELinux is switched off to make a module work | The modules never change SELinux's mode. The lab runs Rocky and Alma in enforcing mode, and fails on a denial for these services in the audit log. |
| **T-PLAT-05** | Secrets show in service files or process lists | They stay in files readable by the service's user or by root only, or go through `secret_env`, as today. |
| **T-PLAT-06** | EPEL widens what a host trusts | Off unless the caller asks for it (3.4). |
| **T-PLAT-07** | Indexes that are silently wrong on a replica with another C library | The order of text is PostgreSQL's own, or `C` (3.7); the lab checks it on a mixed cluster. |

## 5. Tests and acceptance

Tests first, with mocked hosts: for each module, one test per family, one mixed cluster, one unsupported host (nothing may change on any host), and both processors.

The library's lab gets machines of each family. A release needs all of these to pass, each applied twice, with no change the second time:

1. OpenBao, Kafka: five hosts, one each of Ubuntu, Debian, Rocky, Alma and Alpine.
2. OpenBao, Kafka: three Rocky hosts.
3. OpenLDAP on each family. Keycloak on Ubuntu, Rocky and Alpine, logging in people of an OpenLDAP that runs on another family.
4. Patroni: three hosts of Ubuntu, Debian and Rocky; three Rocky hosts. On the mixed one, a table with an index over accented and mixed-case text gives the same rows in the same order on every member, and `amcheck` finds no error on any.
5. In the mixed clusters, the active member (or controller) is stopped, another one takes over, and the first one rejoins. Every member's service is running again after a restart of its host.

## 6. Second stage: BSD

OpenBao publishes FreeBSD, NetBSD and OpenBSD binaries for amd64 and arm64, so the software is not the obstacle. The engine is, on FreeBSD:

- `pkg.package` does not know `pkg`;
- `service.service` cannot enable a service, which FreeBSD does with `sysrc`;
- `user.user` and `group.group` need `pw`: FreeBSD's `adduser` takes other options than BusyBox's;
- the lab has no BSD machine (B-10).

FreeBSD comes first, with the engine's work specified on its own. Then `lib/platform.star` gains an rc.d template and the family `freebsd`, and `openbao` runs there. NetBSD and OpenBSD follow only on request.

## 7. Order of work

1. `lib/platform.star`, its tests, and the lab with several systems. Done on 2026-12-26.
2. `openbao`. Done on 2026-12-26.
3. `iam`: Keycloak and OpenLDAP. Done on 2026-12-26.
4. `patroni`. Done on 2026-12-26.
5. `kafka`. Done on 2026-12-26.
6. A release of the library, with the manuals updated: 0.3.0 on 2026-12-26 with steps 1 to 3, and 0.4.0 with the rest.
7. FreeBSD: the engine, the lab, then `openbao`.

Each step is a pull request of its own.
