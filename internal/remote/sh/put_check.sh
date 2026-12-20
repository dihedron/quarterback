# put, first half: PATH MODE OWNER SHA256. A file that already has the content
# is brought to its mode and owner in place, and not transferred.
sr_trusted_parent "$1" "$3" new
if [ -f "$1" ] && [ ! -L "$1" ] && [ -r "$1" ] && [ "$(sr_sha256 "$1")" = "$4" ]; then
	sr_trusted_parent "$1" "$3"
	if [ -L "$1" ]; then
		sr_fail "$1 is a symbolic link" precondition
	fi
	if [ -n "$3" ]; then
		chown -h -- "$3" "$1"
	fi
	if [ -L "$1" ]; then
		sr_fail "$1 is a symbolic link" precondition
	fi
	chmod -- "$2" "$1"
	sr_emit out same true
fi
