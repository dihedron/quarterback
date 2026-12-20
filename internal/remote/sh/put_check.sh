# put, first half: PATH MODE OWNER SHA256. A file that already has the content
# is brought to its mode and owner in place, and not transferred.
if [ -f "$1" ] && [ ! -L "$1" ] && [ -r "$1" ] && [ "$(sr_sha256 "$1")" = "$4" ]; then
	if [ -n "$3" ]; then
		chown -- "$3" "$1"
	fi
	chmod -- "$2" "$1"
	sr_emit out same true
fi
