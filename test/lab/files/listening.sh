#!/bin/sh
# Waits up to a minute until something listens on TCP port 22, as sshd does
# once it is up: run by lab.star inside a machine, through LXD's agent.
i=0
while [ "$i" -lt 60 ]; do
	if cat /proc/net/tcp /proc/net/tcp6 2>/dev/null | awk '$2 ~ /:0016$/ && $4 == "0A" { found = 1 } END { exit !found }'; then
		exit 0
	fi
	i=$((i + 1))
	sleep 1
done
echo "nothing listens on port 22" >&2
exit 1
