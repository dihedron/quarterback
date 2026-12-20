# file_tempdir: makes a private directory and says where.
if [ -n "${1:-}" ]; then
	sr_have df || sr_missing df
	df -Pk /tmp | awk -v bytes="$1" 'NR == 2 { ok = ($4 * 1024 >= bytes) } END { exit !ok }' ||
		sr_fail "cannot confirm enough space in /tmp for the archive" precondition
fi
dir=$(sr_mktemp -d) || sr_fail "cannot create directory in /tmp"
sr_emit out path "$dir"
