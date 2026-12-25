# CIS hardening of Rocky Linux 9

A course that hardens Rocky Linux 9 after the CIS Benchmark, server profile, level 1 or 2. It is the sister of [`cis-ubuntu-24.04`](../cis-ubuntu-24.04), with the same structure and parameters.

The checks that score it follow the CIS Red Hat Enterprise Linux 9 Benchmark v2.0.0, so the course does too. CIS also publishes a benchmark for Rocky Linux 9; its numbering was not compared.

This is not a CIS product and has no certification. It cites the numbers of the recommendations; their text is in the documents that CIS publishes.

## Running it

```bash
cd showcases/cis-rocky-9
sidera course apply -p level=1 site.star                    # level 1
sidera course apply -p level=2 -p reboot=true site.star     # both levels, restarting if needed
sidera course apply -p level=2 audit.star                   # score, with OpenSCAP
```

For every rule of level 2:

```bash
export SUDO_PASSWORD=...                                     # at least 14 characters of 4 classes
export SUDO_HASH="$(openssl passwd -6 "$SUDO_PASSWORD")"
export ROOT_HASH="$(openssl passwd -6)"                      # it asks for the password of root
sidera course apply -f fleet-password.star -p level=2 -p reboot=true \
  -p disk=/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_lxd_data \
  -p sudo_password_hash=env:SUDO_HASH \
  -p root_password_hash=env:ROOT_HASH \
  -p grub_password_hash="$(cat grub.hash)" site.star
```

The README of the Ubuntu course explains the parameters. What is different here:

- `root_password_hash`: CIS wants root to have a password, for the console. SSH stays closed to root.
- `grub_password_hash`: the output of `grub2-mkpasswd-pbkdf2`. It is optional, as on Ubuntu, and protects the editing of boot entries, not a plain start.
- SELinux must be on, enforcing or permissive. A host without it has files without labels, and the policy would lock everybody out, so the course stops before it changes anything.

Try it on a copy of the host first. At level 2 a host **stops** when the disk of its audit logs is full, as CIS asks, and SSH forwarding is off.

## Result

Measured on the Rocky Linux 9.9 virtual machine of the lab (2 virtual CPUs, 1 GiB), with OpenSCAP 1.3.16 and the CIS profiles for Rocky Linux 9 in the package `scap-security-guide` 0.1.83, as distributed:

| | Before | After, with all options |
| --- | --- | --- |
| Level 1 rules passed | 149 of 261 | **279 of 279** |
| Level 2 rules passed (they include level 1) | 156 of 290 | **384 of 384** |

The first column was measured before the lab turned SELinux on, which accounts for two rules of level 1 and three of level 2. The totals differ because some rules apply only once a package, such as `audit`, is installed.

| | |
| --- | --- |
| First run, all options | 75 s. The two restarts take 29 s |
| Second run | 10.0 s: 146 operations, 0 changes |

## Choices

- **One logger.** CIS wants journald or rsyslog, not both. The course keeps journald, with its logs on disk, and turns rsyslog off.
- **firewalld**, with the port of SSH and those of `tcp_ports`; the service of nftables is masked.
- **Cryptography** comes from the system-wide policy, with five modules that take out weak algorithms, and not from the settings of `sshd`.
- **PAM** goes through a profile of `authselect` made for the host, a copy of the one in use. A copy does not follow later changes of its original.

It leaves the same things to people as the Ubuntu course, and lists services that run without an SELinux policy of their own.

## What it taught about sidera

Fixed because of it: a file that an operation replaced lost its SELinux label and got the one of its directory, so `/etc/shadow`, for one, could lose the protection of its own label. Files now keep their label, or get the one of the policy if they are new. Long scripts in Starlark strings were easy to escape wrongly; they are files now.

Missing, as on Ubuntu: `service.service` cannot mask a unit (B-21).

Each module declares in its `TOOLS` what it runs on the hosts beyond `sh` and the base utilities, and the packages it installs; `sidera module show cis/storage.star` prints them, and `sidera course preflight` checks them against the scripts. Making them readable changed three scripts: `find -exec` became loops, the scan reads its program from a here-document instead of `sh -c`.
