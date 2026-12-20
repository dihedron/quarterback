# file_write: PATH MODE OWNER SHA256 OLD. Replaces a file with standard input,
# if what is there still has the checksum OLD ("absent": nothing is there;
# empty: whatever it is).
sr_trusted_parent "$1" "$3" new
if [ -L "$1" ] || { [ -e "$1" ] && [ ! -f "$1" ]; }; then
	sr_fail "$1 is not a regular file" precondition
fi
new=$(sr_mktemp "$(sr_dirname "$1")") || sr_fail "cannot write in the directory of $1"
trap 'rm -f -- "$new"' EXIT
cat >"$new"
if [ "$(sr_sha256 "$new")" != "$4" ]; then
	sr_fail "the content arrived damaged"
fi
if [ -n "$3" ]; then
	chown -- "$3" "$new" || sr_fail "cannot give $1 to $3"
fi
chmod -- "$2" "$new"
# as late as possible
have=absent
if [ -e "$1" ]; then
	have=$(sr_sha256 "$1")
fi
if [ -n "$5" ] && [ "$have" != "$5" ]; then
	sr_fail "$1 was changed by someone else in the meantime" concurrent_modification
fi
sr_replace "$new" "$1"
