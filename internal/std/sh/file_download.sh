# file_download: URL PATH MODE OWNER SHA256. The host fetches the file itself.
new=$(qb_mktemp "$(qb_dirname "$2")") || qb_fail "cannot write in the directory of $2"
trap 'rm -f -- "$new"' EXIT
qb_fetch "$1" "$new" >&2 || qb_fail "cannot download $1" download
sum=$(qb_sha256 "$new")
if [ -n "$5" ] && [ "$sum" != "$5" ]; then
	qb_fail "$1 has the checksum $sum, not $5" checksum
fi
if [ -n "$4" ]; then
	chown -- "$4" "$new" || qb_fail "cannot give $2 to $4"
fi
chmod -- "$3" "$new"
qb_replace "$new" "$2"
qb_emit out sha256 "$sum"
