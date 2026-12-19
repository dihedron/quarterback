# wait_port: PORT. Fails unless something on this host listens on the TCP port.
no() { qb_fail "nothing listens on port $1" timeout; }
if [ -r /proc/net/tcp ]; then
	hex=$(printf '%04X' "$1")
	cat /proc/net/tcp /proc/net/tcp6 2>/dev/null |
		awk -v p="$hex" '$4 == "0A" && substr($2, length($2) - 3) == p { found = 1 } END { exit !found }' || no "$1"
elif qb_have nc; then
	nc -z 127.0.0.1 "$1" >/dev/null 2>&1 || nc -z ::1 "$1" >/dev/null 2>&1 || no "$1"
else
	qb_missing nc
fi
