#!/bin/sh
log=${0##*/} pass=
while [ $# -gt 0 ]; do
	case $1 in
	--) shift; break ;;
	-u) log="$log -u $2"; shift 2 ;;
	-p) shift 2 ;;
	-S) pass=1; log="$log -S"; shift ;;
	-*) log="$log $1"; shift ;;
	*) break ;;
	esac
done
echo "$log" >>"$LOG"
if [ -n "$pass" ] && [ -z "$NOPASSWD" ]; then
	IFS= read -r p
	[ "$p" = "p 'w" ] || { echo "Sorry, try again." >&2; exit 1; }
fi
exec "$@"
