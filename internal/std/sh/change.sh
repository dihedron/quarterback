# change.sh: ahead of the scriptlets that find out what to change and make it.
# The first argument is check or apply.
mode=$1
shift

# change MESSAGE COMMAND...: reports a change, and makes it in apply mode.
change() {
	message=$1
	shift
	qb_changed
	qb_diff "$message"
	if [ "$mode" = apply ]; then
		"$@" </dev/null >&2 3>&- || qb_fail "$message: failed"
	fi
}

# in_file FILE NAME: the line of passwd or group for a name.
in_file() { awk -F: -v n="$2" '$1 == n { print; exit }' "$1"; }

# gid_of GROUP: its number; nothing if there is no such group.
gid_of() {
	case $1 in
	*[!0-9]*) in_file /etc/group "$1" | cut -d : -f 3 ;;
	*) printf '%s\n' "$1" ;;
	esac
}
