# file_write: PATH MODE OWNER SHA256 OLD. Replaces a file with standard input,
# if what is there still has the checksum OLD ("absent": nothing is there;
# empty: whatever it is).
if [ -L "$1" ] || { [ -e "$1" ] && [ ! -f "$1" ]; }; then
	qb_fail "$1 is not a regular file" precondition
fi
new=$(qb_mktemp "$(qb_dirname "$1")") || qb_fail "cannot write in the directory of $1"
trap 'rm -f -- "$new"' EXIT
cat >"$new"
if [ "$(qb_sha256 "$new")" != "$4" ]; then
	qb_fail "the content arrived damaged"
fi
if [ -n "$3" ]; then
	chown -- "$3" "$new" || qb_fail "cannot give $1 to $3"
fi
chmod -- "$2" "$new"
# as late as possible
have=absent
if [ -e "$1" ]; then
	have=$(qb_sha256 "$1")
fi
if [ -n "$5" ] && [ "$have" != "$5" ]; then
	qb_fail "$1 was changed by someone else in the meantime" concurrent_modification
fi
qb_replace "$new" "$1"
