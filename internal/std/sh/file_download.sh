# file_download: URL PATH MODE OWNER SHA256. The host fetches the file itself.
sr_trusted_parent "$2" "$4" new
new=$(sr_mktemp "$(sr_dirname "$2")") || sr_fail "cannot write in the directory of $2"
trap 'rm -f -- "$new"' EXIT
sr_fetch "$1" "$new" "$5" >&2 || sr_fail "cannot download $1" download
sum=$(sr_sha256 "$new")
if [ -n "$5" ] && [ "$sum" != "$5" ]; then
	sr_fail "$1 has the checksum $sum, not $5" checksum
fi
if [ -n "$4" ]; then
	chown -- "$4" "$new" || sr_fail "cannot give $2 to $4"
fi
chmod -- "$3" "$new"
sr_replace "$new" "$2"
sr_emit out sha256 "$sum"
