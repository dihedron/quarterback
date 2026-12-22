#!/usr/bin/env bash
# The same operations with sidereal and with Ansible, on the machines of the
# lab (../lab/lab.sh up). Needs sidereal and ansible-playbook in PATH, and
# the collections community.general and ansible.posix.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
export ANSIBLE_PIPELINING=1 ANSIBLE_FORKS=50 ANSIBLE_PYTHON_INTERPRETER=auto_silent

timed() {
	local start=${EPOCHREALTIME/[.,]/} out
	out="$("${@:2}" 2>&1)" || { printf '%s\n%s failed\n' "$out" "$1" >&2; exit 1; }
	printf '%-28s %6d ms\n' "$1" $(((${EPOCHREALTIME/[.,]/} - start) / 1000))
}

for hosts in ubuntu all; do
	limit=()
	[[ "$hosts" == all ]] || limit=(--limit "host:$hosts")
	sidereal course apply -o plain clean.star >/dev/null 2>&1
	timed "sidereal $hosts, first" sidereal course apply -o plain "${limit[@]}" bench.star
	timed "sidereal $hosts, second" sidereal course apply -o plain "${limit[@]}" bench.star
	sidereal course apply -o plain clean.star >/dev/null 2>&1
	timed "ansible $hosts, first" ansible-playbook -i fleet.ini -l "$hosts" bench.yml
	timed "ansible $hosts, second" ansible-playbook -i fleet.ini -l "$hosts" bench.yml
done
sidereal course apply -o plain clean.star >/dev/null 2>&1
