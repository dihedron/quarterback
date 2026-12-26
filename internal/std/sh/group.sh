# user.group: NAME STATE GID SYSTEM
name=$1 state=$2 gid=$3 system=$4

os=$(sr_os)
# needs: as need, where the tools may be missing. The BSDs have theirs.
needs() { case $os in FreeBSD | OpenBSD | NetBSD) ;; *) need "$@" ;; esac; }

add() {
	case $os in
	FreeBSD | OpenBSD | NetBSD) [ -n "$gid" ] || [ "$system" = 0 ] || gid=$(spare_id) system=0 ;;
	esac
	if [ "$os" = FreeBSD ]; then
		set -- -n "$name"
		[ -z "$gid" ] || set -- "$@" -g "$gid"
		pw groupadd "$@"
	elif sr_have groupadd; then
		set --
		[ -z "$gid" ] || set -- "$@" -g "$gid"
		[ "$system" = 0 ] || set -- "$@" -r
		groupadd "$@" -- "$name"
	elif sr_have addgroup; then
		set --
		[ -z "$gid" ] || set -- "$@" -g "$gid"
		[ "$system" = 0 ] || set -- "$@" -S
		addgroup "$@" "$name"
	else
		echo "neither groupadd nor addgroup is installed" >&2
		return 1
	fi
}
remove() { if [ "$os" = FreeBSD ]; then pw groupdel -n "$name"; elif sr_have groupdel; then groupdel -- "$name"; else delgroup "$name"; fi; }
set_gid() { if [ "$os" = FreeBSD ]; then pw groupmod -n "$name" -g "$gid"; else groupmod -g "$gid" -- "$name"; fi; }

plan() {
	entry=$(in_file /etc/group "$name")
	if [ "$state" = absent ]; then
		if [ -n "$entry" ]; then
			need_root "removing a group"
			needs "removing a group" "" groupdel delgroup
			change "remove group $name" remove
		fi
	elif [ -z "$entry" ]; then
		need_root "adding a group"
		needs "adding a group" "" groupadd addgroup
		change "add group $name" add
	elif [ -n "$gid" ] && [ "$(gid_of "$name")" != "$gid" ]; then
		need_root "changing a group"
		needs "changing the gid of group $name" "Alpine has it in the package shadow" groupmod
		change "gid of group $name: $(gid_of "$name") -> $gid" set_gid
	fi
}
converge plan
[ "$state" = absent ] || sr_emit out gid "$(gid_of "$name")"
