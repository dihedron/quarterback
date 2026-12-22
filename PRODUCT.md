# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Platform and operations engineers (SREs, infrastructure engineers) who automate fleets of hosts over SSH, often coming from Ansible, and want automation they can reason about before they run it.

## Product Purpose

sidereal is an agentless automation engine: programs, called courses, are written in Starlark and applied to a fleet of hosts over SSH from one controller. Success is a run that does what the course says, ends, and leaves an entry in the logbook that can be replayed and compared.

## Positioning

A course you can trust: courses always end (no unbounded loops, no recursion, step budgets and deadlines), see no clock, randomness or environment except through `ctx`, and take the same path given the same fleet, parameters and operation results. You know the route before you set out.

## Operating Context

Engineers write courses in a project directory (`fleet.star`, `site.star`, `sidereal.yaml`, `sidereal.lock`), check them with `sidereal course preflight`, apply them with `sidereal course apply`, and read past runs with `sidereal logbook`. Targets need only `sshd` and a POSIX `sh`. Plugins (Go, gRPC) add operations, such as the LXD plugin.

## Capabilities and Constraints

- Terminology (spec §13, Names): course, apply, preflight, simulate, fleet, logbook. One execution is a run.
- Agentless: nothing is installed or left on targets. The engine owns SSH; plugins never hold credentials.
- Explicit data flow: no global mutable state, no fact cache, no variable precedence.
- Static Go binaries for Linux, macOS and Windows; signed releases.
- Pre-1.0: version 0.1.0 as of 2026-12-22.

## Brand Commitments

- Name: sidereal (lower case in prose and commands). Wordmark and tagline in Noto Sans (Bold and Regular, SIL Open Font License), as in `assets/logo/sidereal-social.png`.
- Metaphor: a star journey. Courses, the fleet and the logbook are binding vocabulary.
- The mark must work as the GitHub avatar and in the README, as a favicon and small icons (16 to 32 px), and in the terminal and docs (monochrome or one colour, PDF guides).
- The mark (chosen 2026-12-22): a sidereal dial. A navy squircle with gently curved sides holds a 24-hour dial (long ticks every six hours); a yellow course sweeps clockwise round it from lower left to upper right and ends on a white four-pointed star. A dial is bounded, as every course ends. Files: `assets/logo/` (`sidereal.svg`; `sidereal-small.svg`, with the long ticks only, for 32 px and below; `sidereal-mono.svg`, in one ink, for the terminal and the guides; PNGs and `favicon.ico`). Canvas: https://claude.ai/artifact/9ZXkE93Gm9TccZBkPJigpL
- Alternative kept on the canvas: a single yellow S-shaped light course ending on the brightest white four-pointed star, on navy.

## Evidence on Hand

- Showcases: CIS hardening of Ubuntu 24.04 and Rocky Linux 9, scoring 100% in OpenSCAP (`showcases/`).
- No testimonials, customers or benchmarks beyond `test/bench`; none may be invented.

## Product Principles

1. Explicit over implicit: what a course does is visible in its code.
2. Termination and determinism: every course ends and can be replayed.
3. Minimal footprint on targets: sshd and sh, nothing left behind.
4. Destructive steps need an explicit opt-in.
