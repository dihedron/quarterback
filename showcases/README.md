# Showcases

Complete courses for real jobs. Each is three things at once: an example to read, an integration test of sidereal on the machines of the lab ([`test/lab`](../test/lab)), and a measure of what the language and the operations still miss.

| Showcase | What it does | Judged by |
| --- | --- | --- |
| [`cis-ubuntu-24.04`](cis-ubuntu-24.04) | Hardens Ubuntu 24.04 after the CIS Benchmark, level 1 and 2 | OpenSCAP: all applicable rules of both profiles pass |
| [`cis-rocky-9`](cis-rocky-9) | Hardens Rocky Linux 9 after the CIS Benchmark of RHEL 9, level 1 and 2 | OpenSCAP, with the content that Rocky Linux packages |

`go test ./internal/command/course` checks that every course here loads. Each README says how to run the course against the lab, and records the result.
