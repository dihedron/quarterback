#!/usr/bin/env bash
# The soak run of sidera (.specs/sidera-soak.md): the lab's machines and the
# soak-* containers, converged, drifted, faulted and checked in a loop for
# hours. The workloads are courses (soak.star, chaos.star, limits.star,
# churn.star); this script drives them, injects the faults, samples the
# processes and writes one JSON line per iteration in .soak/RUN/.
# shellcheck disable=SC2015 # "check && ok || fail": ok does not fail
set -Eeuo pipefail
# a set -e exit names its line, so a stop is never silent
on_err() {
	local rc=$? line=$1 cmd=$2
	[[ $- == *e* ]] || return 0
	echo "$(date -u +%H:%M:%S) error: line $line: $cmd (exit $rc)" >&2
	if [[ -n "${RUN:-}" ]]; then echo "error: line $line: $cmd (exit $rc)" >>"$RUN/status"; fi
}
trap 'on_err "$LINENO" "$BASH_COMMAND"' ERR

SOAK_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LAB_DIR="$(cd "$SOAK_DIR/.." && pwd)"
REPO_DIR="$(cd "$LAB_DIR/../.." && pwd)"
STATE="$SOAK_DIR/.state"
RUNS="$SOAK_DIR/.soak"
PROJECT=sidera-lab

: "${SOAK_HOURS:=8}"
: "${SOAK_ALPINE:=32}"
: "${SOAK_DEBIAN:=16}"
: "${SOAK_TIMEOUT:=20m}"    # of a run
: "${SOAK_OP_TIMEOUT:=3m}"  # of an operation
: "${SOAK_HANG:=1500}"      # seconds after which a run counts as hung
: "${SOAK_LEASE_WAIT:=1080}" # seconds a killed run's leases may hold the next one back
: "${SOAK_SEED:=$(date +%s)}"

usage() {
	cat <<USAGE
usage: soak.sh <command>

  preflight        resources, the lab, git and gcc; builds sidera and sidera-race
  up               the soak-* containers, and the baseline of their /tmp
  run              the loop, for SOAK_HOURS (default 8); a product failure stops it
  report [RUN]     the summary of a run (default: the last one)
  down             the soak-* containers removed
  help             this text

settings: SOAK_HOURS, SOAK_ALPINE, SOAK_DEBIAN, SOAK_TIMEOUT, SOAK_OP_TIMEOUT, SOAK_SEED
USAGE
}

say() { printf '%s %s\n' "$(date -u +%H:%M:%S)" "$*"; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

lxc() { command lxc "$@" </dev/null; }
lxp() { lxc --project "$PROJECT" "$@"; }
containers() { lxp list '^soak-[ad]-' -c n -f csv | sort -V; }
machines() { lxp list -c n -f csv | grep -v '^soak-' | sort; }

# --- Preparation ---------------------------------------------------------------

cmd_preflight() {
	local mem disk
	mem=$(($(awk '/MemAvailable/ { print $2 }' /proc/meminfo) / 1024))
	disk=$(df -Pm "$SOAK_DIR" | awk 'NR == 2 { print $4 }')
	((mem >= 6144)) || die "memory: 6144 MiB needed, $mem MiB available"
	((disk >= 20480)) || die "disk: 20480 MiB needed, $disk MiB available"
	[[ -f "$LAB_DIR/.state/id_ed25519" ]] || die "the lab is not up: test/lab/lab.sh up"
	for t in jq go gcc tc; do command -v "$t" >/dev/null || die "$t not found"; done
	grep -qx ubuntu <<<"$(lxp list -c n -f csv)" || die "the lab's machines are not there: test/lab/lab.sh up"
	mkdir -p "$STATE" && chmod 700 "$STATE"
	cp "$LAB_DIR/.state/id_ed25519" "$LAB_DIR/.state/id_ed25519.pub" "$STATE/"
	[[ -f "$STATE/token" ]] || head -c 24 /dev/urandom | base64 | tr -d '/+=' >"$STATE/token"
	chmod 600 "$STATE/token" "$STATE/id_ed25519"
	(cd "$REPO_DIR" && go build -o "$STATE/sidera" ./cmd/sidera && CGO_ENABLED=1 go build -race -o "$STATE/sidera-race" ./cmd/sidera)
	say "preflight ok: $mem MiB free, $disk MiB on disk, sidera $(git -C "$REPO_DIR" rev-parse --short HEAD) built"
}

sidera() { (cd "$SOAK_DIR" && "$STATE/sidera" "$@"); }

cmd_up() {
	cmd_preflight
	sidera course apply -o plain containers.star -p alpine="$SOAK_ALPINE" -p debian="$SOAK_DEBIAN" >"$STATE/up.log" 2>&1 || {
		tail -20 "$STATE/up.log"
		die "containers.star failed: $STATE/up.log"
	}
	local c
	for c in $(containers); do
		lxp exec "$c" -- sh -c 'ls -A /tmp' >"$STATE/tmp.$c" 2>/dev/null || true
	done
	say "up: $(containers | wc -l) containers, $(machines | wc -l) machines"
}

cmd_down() {
	sidera course apply -o plain containers.star -p alpine="$SOAK_ALPINE" -p debian="$SOAK_DEBIAN" -p state=absent >/dev/null
	sidera course apply -o plain churn.star -p state=absent >/dev/null
	say "down: the soak's containers are gone"
}

# --- One sampled run -----------------------------------------------------------

# run NAME BIN ARGS...: sidera ARGS in the soak's project, its events in
# $IT/NAME.jsonl, sampled every second (RSS in KiB, descriptors, threads,
# children). Sets RC, RSS, FDS, THREADS, ORPHANS, HUNG and SECS.
run() {
	local name="$1" bin="$2" pid start kids k
	shift 2
	start=$SECONDS RSS=0 FDS=0 THREADS=0 ORPHANS=0 HUNG=0 kids=""
	(cd "$SOAK_DIR" && exec "$bin" "$@") >"$IT/$name.jsonl" 2>"$IT/$name.err" &
	pid=$!
	while kill -0 "$pid" 2>/dev/null; do
		local s r f t
		s="/proc/$pid/status"
		r=$(awk '/^VmRSS/ { print $2 }' "$s" 2>/dev/null || echo 0)
		t=$(awk '/^Threads/ { print $2 }' "$s" 2>/dev/null || echo 0)
		f=$({ find "/proc/$pid/fd" -mindepth 1 -maxdepth 1 2>/dev/null || true; } | wc -l)
		((${r:-0} > RSS)) && RSS=$r
		((${f:-0} > FDS)) && FDS=$f
		((${t:-0} > THREADS)) && THREADS=$t
		kids+=" $({ pgrep -P "$pid" || true; } | tr '\n' ' ')"
		if ((SECONDS - start > SOAK_HANG)); then
			HUNG=1
			kill -9 "$pid" 2>/dev/null || true
		fi
		sleep 1
	done
	set +e
	wait "$pid"
	RC=$?
	set -e
	SECS=$((SECONDS - start))
	sleep 1
	for k in $kids; do
		kill -0 "$k" 2>/dev/null && ORPHANS=$((ORPHANS + 1)) && kill -9 "$k" 2>/dev/null || true
	done
	PEAK_RSS=$((RSS > PEAK_RSS ? RSS : PEAK_RSS))
	PEAK_FDS=$((FDS > PEAK_FDS ? FDS : PEAK_FDS))
	((ORPHANS == 0)) || failure "$name left $ORPHANS processes behind"
	((HUNG == 0)) || failure "$name hung past ${SOAK_HANG}s"
	return 0
}

apply() { local name="$1" bin="$2"; shift 2; run "$name" "$bin" course apply -o json --timeout "$SOAK_TIMEOUT" --op-timeout "$SOAK_OP_TIMEOUT" "$@"; }

# changed FILE: the hosts with an operation that changed (or would), sorted.
changed() { jq -r 'select(.type == "op.end" and .attrs.changed == true and .attrs.host != "-") | .attrs.host' "$1" 2>/dev/null | sort -u | tr '\n' ' '; }
# failed FILE: host op of each failed operation.
failed() { jq -r 'select(.type == "op.end" and .attrs.ok == false) | "\(.attrs.host) \(.attrs.op)"' "$1" 2>/dev/null; }

FAILURES=()
failure() {
	FAILURES+=("$*")
	say "FAIL $*"
}

# same WHAT WANT GOT: the two sets of host names are equal.
same() {
	local a b
	a=$(tr ' ' '\n' <<<"$2" | { grep -v '^$' || true; } | sort -u | tr '\n' ' ')
	b=$(tr ' ' '\n' <<<"$3" | { grep -v '^$' || true; } | sort -u | tr '\n' ' ')
	[[ "$a" == "$b" ]] || failure "$1: want [$a], got [$b]"
}

# errors_named FILE: every failed operation names its host and operation.
errors_named() {
	local bad
	bad=$({ jq -r 'select(.type == "op.end" and .attrs.ok == false and ((.attrs.host // "") == "" or (.attrs.op // "") == "")) | .seq' "$1" || true; } | head -1)
	[[ -z "$bad" ]] || failure "$1: a failed operation without its host or operation (event $bad)"
}

# --- Faults --------------------------------------------------------------------

FAULTS=(sshd restart netem drop fill plugin)

# fault KIND VICTIM: started in the background after a few seconds, undone
# by unfault.
fault() {
	local kind="$1" v="$2"
	sleep $((3 + RANDOM % 8))
	case "$kind" in
	sshd) lxp exec "$v" -- sh -c 'rc-service sshd stop 2>/dev/null || systemctl stop ssh' || true ;;
	restart) lxp restart "$v" --force || true ;;
	netem) lxp exec "$v" -- sh -c 'tc qdisc add dev eth0 root netem delay 300ms loss 5%' || true ;;
	drop) lxp exec "$v" -- sh -c 'iptables -I INPUT -p tcp --dport 22 -j DROP 2>/dev/null || nft add table inet soak' || true ;;
	fill) lxp exec "$v" -- sh -c 'dd if=/dev/zero of=/tmp/soak-fill bs=1M count=100000 2>/dev/null; true' || true ;;
	# the children of the newest sidera, never of PID 1: with no sidera
	# running that would kill every process of the user's own (a logout)
	plugin)
		pkill -9 -f "$STATE/sidera.*plugin" 2>/dev/null ||
			{ p=$(pgrep -n -f "$STATE/sidera") && pkill -9 -P "$p"; } 2>/dev/null || true
		;;
	esac
}

unfault() {
	local v="$1"
	lxp start "$v" 2>/dev/null || true
	lxp exec "$v" -- sh -c 'tc qdisc del dev eth0 root 2>/dev/null; iptables -D INPUT -p tcp --dport 22 -j DROP 2>/dev/null; rm -f /tmp/soak-fill; rc-service sshd start 2>/dev/null || systemctl start ssh; true' || true
}

# --- The loop ------------------------------------------------------------------

iteration() {
	local i="$1" seed="$2" bin kind mode victim drift="" want="" predicted got d h a hosts n other
	RANDOM=$seed
	IT="$RUN/it-$(printf %03d "$i")"
	mkdir -p "$IT"
	FAILURES=() PEAK_RSS=0 PEAK_FDS=0
	bin="$STATE/sidera"
	((i % 4 == 0)) && bin="$STATE/sidera-race"
	mapfile -t hosts < <(containers; machines)

	mode=plain
	if ((i > 1 && i % 4 == 1)); then mode="kill"
	elif ((i % 4 == 3)); then mode=concurrent
	elif ((i % 3 == 0)); then mode=fault
	fi

	# drift
	if ((i > 1)); then
		local actions=(rm edit chmod stop unpkg unuser) list=()
		n=$((1 + RANDOM % 10))
		for ((d = 0; d < n; d++)); do
			h=${hosts[RANDOM % ${#hosts[@]}]}
			a=${actions[RANDOM % ${#actions[@]}]}
			list+=("$h:$a")
			want+="$h "
		done
		drift=$(printf '%s\n' "${list[@]}" | jq -Rsc 'split("\n") | map(select(. != ""))')
		apply chaos "$STATE/sidera" chaos.star -p drift="$drift"
		((RC == 0 || RC == 2)) || failure "chaos.star exited $RC"
	fi

	# predict, then converge
	run simulate "$bin" course simulate -o json --detailed-exitcode --timeout "$SOAK_TIMEOUT" soak.star
	((RC == 0 || RC == 2)) || failure "simulate exited $RC: $(tail -1 "$IT/simulate.err")"
	predicted=$(changed "$IT/simulate.jsonl")
	same "simulate predicts the drift" "$want" "$predicted"

	victim=""
	case "$mode" in
	plain | fault)
		if [[ $mode == fault ]]; then
			mapfile -t cs < <(containers)
			victim=${cs[RANDOM % ${#cs[@]}]}
			kind=${FAULTS[RANDOM % ${#FAULTS[@]}]}
			fault "$kind" "$victim" &
			local fpid=$!
		fi
		apply converge "$bin" --detailed-exitcode soak.star
		got=$(changed "$IT/converge.jsonl")
		errors_named "$IT/converge.jsonl"
		if [[ $mode == fault ]]; then
			wait "$fpid" || true
			unfault "$victim"
			((RC <= 2)) || failure "converge under fault $kind exited $RC"
			# the hosts the fault did not reach converge as predicted
			other=$(tr ' ' '\n' <<<"$want" | { grep -vx "$victim" || true; } | tr '\n' ' ')
			same "converge under $kind on $victim" "$other" "$(tr ' ' '\n' <<<"$got" | { grep -vx "$victim" || true; } | tr '\n' ' ')"
			sleep 5
			apply repair "$bin" --detailed-exitcode soak.star
			((RC == 0 || RC == 2)) || failure "repair after $kind exited $RC: $(failed "$IT/repair.jsonl" | head -3 | tr '\n' ';')"
		else
			((RC == 0 || RC == 2)) || failure "converge exited $RC: $(failed "$IT/converge.jsonl" | head -3 | tr '\n' ';')"
			same "converge changes the drift" "$want" "$got"
		fi
		;;
	kill)
		kind=controller
		(cd "$SOAK_DIR" && exec "$bin" course apply -o json --timeout "$SOAK_TIMEOUT" soak.star) >"$IT/killed.jsonl" 2>&1 &
		local kpid=$! waited=0 at=$((20 + RANDOM % 400)) done_ops=0
		# killed after a random number of its ~700 operations, never after its end
		while kill -0 "$kpid" 2>/dev/null; do
			done_ops=$({ grep -c '"op.end"' "$IT/killed.jsonl" || true; })
			((done_ops < at)) || break
			sleep 0.2
		done
		kill -9 "$kpid" 2>/dev/null || true
		if grep -q '"run.end"' "$IT/killed.jsonl"; then
			failure "the controller kill came after the run's end ($done_ops of $at operations)"
		fi
		wait "$kpid" 2>/dev/null || true
		pkill -9 -f "$STATE/sidera" 2>/dev/null || true # its plugins
		# the next runs wait for the dead run's leases, or take them over
		while :; do
			apply recover "$bin" soak.star
			((RC == 0)) && break
			grep -q 'lease' "$IT/recover.jsonl" "$IT/recover.err" || {
				failure "recovery failed, not on a lease: $(failed "$IT/recover.jsonl" | head -3 | tr '\n' ';')"
				break
			}
			waited=$((waited + SECS + 60))
			((waited < SOAK_LEASE_WAIT)) || {
				failure "the killed run's leases held for more than ${SOAK_LEASE_WAIT}s"
				break
			}
			sleep 60
		done
		grep -q 'took over the expired lease' <<<"$(jq -r 'select(.type == "warn") | .attrs.msg' "$IT/recover.jsonl" 2>/dev/null)" ||
			say "note: no lease was taken over (the killed run held none)"
		;;
	concurrent)
		kind=concurrent
		n=${#hosts[@]}
		local a_hosts b_hosts la lb
		a_hosts=("${hosts[@]:0:$((n * 6 / 10))}")
		b_hosts=("${hosts[@]:$((n * 4 / 10))}")
		la=$(printf 'host:%s or ' "${a_hosts[@]}")
		lb=$(printf 'host:%s or ' "${b_hosts[@]}")
		(cd "$SOAK_DIR" && exec "$bin" course apply -o json --timeout "$SOAK_TIMEOUT" --limit "${la% or }" soak.star) >"$IT/run-a.jsonl" 2>"$IT/run-a.err" &
		local pa=$!
		(cd "$SOAK_DIR" && exec "$bin" course apply -o json --timeout "$SOAK_TIMEOUT" --limit "${lb% or }" soak.star) >"$IT/run-b.jsonl" 2>"$IT/run-b.err" &
		local pb=$!
		wait "$pa" || true
		wait "$pb" || true
		local both
		both=$(comm -12 <(changed "$IT/run-a.jsonl" | tr ' ' '\n' | sort) <(changed "$IT/run-b.jsonl" | tr ' ' '\n' | sort) | { grep -v '^$' || true; } | tr '\n' ' ')
		[[ -z "$both" ]] || failure "two runs changed the same hosts: $both"
		errors_named "$IT/run-a.jsonl"
		errors_named "$IT/run-b.jsonl"
		;;
	esac

	# quiet: nothing left to change, and nothing left behind
	apply quiet "$bin" --detailed-exitcode soak.star
	[[ $RC == 0 ]] || failure "the quiet converge exited $RC (2: it changed [$(changed "$IT/quiet.jsonl")])"
	local c left=0
	for c in $(containers | shuf -n 3 --random-source=<(yes "$seed")); do
		lxp exec "$c" -- sh -c 'ls -A /tmp/.sidera-lease 2>/dev/null; ls -A /tmp' 2>/dev/null | grep -vx '.sidera-lease' | sort >"$IT/tmp.$c" || true
		if [[ -f "$STATE/tmp.$c" ]] && [[ -n "$(comm -13 <(sort "$STATE/tmp.$c") "$IT/tmp.$c")" ]]; then
			left=$((left + 1))
			failure "$c: left in /tmp: $(comm -13 <(sort "$STATE/tmp.$c") "$IT/tmp.$c" | tr '\n' ' ')"
		fi
	done

	# static checks and the course tests
	local f
	for f in soak.star chaos.star limits.star churn.star containers.star; do
		run "preflight-${f%.star}" "$bin" course preflight "$f"
		((RC == 0)) || failure "preflight $f exited $RC"
	done
	run tests "$bin" course test .
	((RC == 0)) || failure "course test exited $RC"
	for d in "$REPO_DIR"/showcases/*/; do
		compgen -G "$d*_test.star" >/dev/null || continue
		(cd "$d" && "$bin" course test .) >>"$IT/showcases.out" 2>&1 || failure "course test of showcase $(basename "$d") failed"
	done

	# limits
	apply limits "$bin" limits.star
	((RC == 0)) || failure "limits.star exited $RC: $(tail -2 "$IT/limits.err" | tr '\n' ' ')"
	run budget "$bin" course apply -o json --max-steps 100000 limits.star:budget
	((RC == 4)) && grep -qi 'step' "$IT/budget.jsonl" "$IT/budget.err" || failure "the step budget did not stop limits.star:budget (exit $RC)"

	# plugin churn, every other iteration
	if ((i % 2 == 0)); then
		run churn-sim "$bin" course simulate -o json churn.star
		((RC == 0 || RC == 2)) || failure "churn simulate exited $RC"
		apply churn-up "$bin" churn.star
		((RC == 0)) || failure "churn.star exited $RC"
		apply churn-down "$bin" churn.star -p state=absent
		((RC == 0)) || failure "churn.star absent exited $RC"
		[[ -z "$(lxp list '^soak-x-' -c n -f csv)" ]] || failure "churn left soak-x-* instances"
	fi

	# the token never shows
	if grep -rqF "$(cat "$STATE/token")" "$IT" "$SOAK_DIR/.sidera/runs" 2>/dev/null; then
		failure "the soak's secret token is in the events, logs or logbook"
	fi

	local free_mb free_disk logbook
	free_mb=$(($(awk '/MemAvailable/ { print $2 }' /proc/meminfo) / 1024))
	free_disk=$(df -Pm "$SOAK_DIR" | awk 'NR == 2 { print $4 }')
	logbook=$(du -sm "$SOAK_DIR/.sidera" 2>/dev/null | cut -f1)
	jq -nc --argjson i "$i" --argjson seed "$seed" --arg mode "$mode" --arg kind "${kind:-}" --arg victim "$victim" \
		--arg bin "$(basename "$bin")" --arg drift "$drift" --arg want "$want" --arg predicted "$predicted" \
		--argjson rss "$PEAK_RSS" --argjson fds "$PEAK_FDS" --argjson free_mb "$free_mb" --argjson free_disk "$free_disk" \
		--argjson logbook "${logbook:-0}" --argjson secs "$((SECONDS - ITSTART))" --arg ts "$(date -u +%FT%TZ)" \
		--argjson failures "$(printf '%s\n' "${FAILURES[@]}" | jq -Rsc 'split("\n") | map(select(. != ""))')" \
		'{ts: $ts, i: $i, seed: $seed, mode: $mode, fault: $kind, victim: $victim, bin: $bin, drift: $drift, want: $want,
		  predicted: $predicted, peak_rss_kb: $rss, peak_fds: $fds, free_mb: $free_mb, free_disk_mb: $free_disk,
		  logbook_mb: $logbook, secs: $secs, failures: $failures}' >>"$RUN/iterations.jsonl"
}

cmd_run() {
	local end i=1 seed
	cmd_preflight
	RUN="$RUNS/$(date -u +%Y%m%dT%H%M%SZ)"
	mkdir -p "$RUN"
	ln -sfn "$RUN" "$RUNS/last"
	end=$((SECONDS + SOAK_HOURS * 3600))
	say "soak $RUN: ${SOAK_HOURS}h, seed $SOAK_SEED, $(containers | wc -l) containers, $(machines | wc -l) machines" | tee "$RUN/status"
	trap 'for c in $(containers); do unfault "$c"; done; say "stopped" >>"$RUN/status"' EXIT
	# the baseline: every host converged once, then quiet
	IT="$RUN/baseline" PEAK_RSS=0 PEAK_FDS=0
	mkdir -p "$IT"
	apply converge "$STATE/sidera" soak.star
	((RC == 0)) || die "the baseline converge failed: $(failed "$IT/converge.jsonl" | head -5 | tr '\n' ';')"
	apply quiet "$STATE/sidera" --detailed-exitcode soak.star
	((RC == 0)) || die "the baseline is not quiet (exit $RC): [$(changed "$IT/quiet.jsonl")]"
	say "baseline: converged and quiet" | tee -a "$RUN/status"
	while ((SECONDS < end)); do
		seed=$((SOAK_SEED + i))
		ITSTART=$SECONDS
		say "iteration $i (seed $seed)"
		iteration "$i" "$seed"
		say "iteration $i: $((SECONDS - ITSTART))s, ${#FAILURES[@]} failures, peak RSS ${PEAK_RSS} KiB, peak fds ${PEAK_FDS}" | tee -a "$RUN/status"
		if ((${#FAILURES[@]} > 0)); then
			say "PRODUCT FAILURE in iteration $i: stopped, everything kept in $IT" | tee -a "$RUN/status"
			exit 1
		fi
		i=$((i + 1))
	done
	say "done: $((i - 1)) iterations, no failure" | tee -a "$RUN/status"
}

cmd_report() {
	local run="${1:-$RUNS/last}"
	[[ -f "$run/iterations.jsonl" ]] || die "no iterations in $run"
	jq -s '{
		iterations: length,
		failures: [.[] | select(.failures | length > 0) | {i, mode, fault, failures}],
		modes: (group_by(.mode) | map({(.[0].mode): length}) | add),
		faults: ([.[] | select(.fault != "")] | group_by(.fault) | map({(.[0].fault): length}) | add),
		rss_kb: {first: .[0].peak_rss_kb, max: (map(.peak_rss_kb) | max), last: .[-1].peak_rss_kb},
		fds: {first: .[0].peak_fds, max: (map(.peak_fds) | max), last: .[-1].peak_fds},
		secs: {min: (map(.secs) | min), max: (map(.secs) | max)},
		free_mb_min: (map(.free_mb) | min), free_disk_mb_min: (map(.free_disk_mb) | min), logbook_mb: .[-1].logbook_mb
	}' "$run/iterations.jsonl"
}

main() {
	local command="${1:-help}"
	(($#)) && shift
	case "$command" in
	preflight) cmd_preflight ;;
	up) cmd_up ;;
	down) cmd_down ;;
	run) cmd_run ;;
	report) cmd_report "$@" ;;
	help | -h | --help) usage ;;
	*) usage >&2 && exit 2 ;;
	esac
}

main "$@"
