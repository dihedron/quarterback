# user.group: NAME STATE GID SYSTEM
name=$1 state=$2 gid=$3 system=$4
entry=$(in_file /etc/group "$name")

add() {
	if qb_have groupadd; then
		set --
		[ -z "$gid" ] || set -- "$@" -g "$gid"
		[ "$system" = 0 ] || set -- "$@" -r
		groupadd "$@" -- "$name"
	elif qb_have addgroup; then
		set --
		[ -z "$gid" ] || set -- "$@" -g "$gid"
		[ "$system" = 0 ] || set -- "$@" -S
		addgroup "$@" "$name"
	else
		echo "neither groupadd nor addgroup is installed" >&2
		return 1
	fi
}
remove() { if qb_have groupdel; then groupdel -- "$name"; else delgroup "$name"; fi; }

if [ "$state" = absent ]; then
	[ -z "$entry" ] || change "remove group $name" remove
	exit 0
fi
if [ -z "$entry" ]; then
	change "add group $name" add
elif [ -n "$gid" ] && [ "$(gid_of "$name")" != "$gid" ]; then
	qb_have groupmod || qb_missing groupmod
	change "gid of group $name: $(gid_of "$name") -> $gid" groupmod -g "$gid" -- "$name"
fi
qb_emit out gid "$(gid_of "$name")"
