# user.user: NAME STATE UID GROUP GROUPS APPEND SHELL HOME COMMENT SYSTEM
# CREATE_HOME REMOVE_HOME. GROUPS is "-" when not given, else names with
# spaces between. The hash of the password, or nothing, is on standard input.
name=$1 state=$2 uid=$3 group=$4 groups=$5 append=$6 shell=$7 home=$8 comment=$9
shift 9
system=$1 create_home=$2 remove_home=$3
IFS= read -r hash || :
entry=$(in_file /etc/passwd "$name")
field() { printf '%s\n' "$entry" | cut -d : -f "$1"; }

add() {
	if qb_have useradd; then
		set --
		[ -z "$uid" ] || set -- "$@" -u "$uid"
		if [ -n "$group" ]; then
			set -- "$@" -g "$group"
		elif [ -n "$(in_file /etc/group "$name")" ]; then
			set -- "$@" -g "$name"
		fi
		[ -z "$shell" ] || set -- "$@" -s "$shell"
		[ -z "$home" ] || set -- "$@" -d "$home"
		[ -z "$comment" ] || set -- "$@" -c "$comment"
		[ "$system" = 0 ] || set -- "$@" -r
		if [ "$create_home" = 1 ]; then set -- "$@" -m; else set -- "$@" -M; fi
		useradd "$@" -- "$name"
	elif qb_have adduser; then
		set -- -D
		[ -z "$uid" ] || set -- "$@" -u "$uid"
		if [ -n "$group" ]; then
			set -- "$@" -G "$group"
		elif [ -n "$(in_file /etc/group "$name")" ]; then
			set -- "$@" -G "$name"
		fi
		[ -z "$shell" ] || set -- "$@" -s "$shell"
		[ -z "$home" ] || set -- "$@" -h "$home"
		[ -z "$comment" ] || set -- "$@" -g "$comment"
		[ "$system" = 0 ] || set -- "$@" -S
		[ "$create_home" = 1 ] || set -- "$@" -H
		adduser "$@" "$name"
	else
		echo "neither useradd nor adduser is installed" >&2
		return 1
	fi
}
remove() {
	set --
	if qb_have userdel; then
		[ "$remove_home" = 0 ] || set -- -r
		userdel "$@" -- "$name"
	else
		[ "$remove_home" = 0 ] || set -- --remove-home
		deluser "$@" "$name"
	fi
}
# modify OPTION VALUE WHAT OLD
modify() {
	if [ "$2" != "$4" ]; then
		qb_have usermod || qb_missing usermod
		change "$3 of $name: $4 -> $2" usermod "$1" "$2" -- "$name"
	fi
}
join() { if qb_have usermod; then usermod -a -G "$1" -- "$name"; else addgroup "$name" "$1"; fi; }
leave() { if qb_have gpasswd; then gpasswd -d "$name" "$1"; else delgroup "$name" "$1"; fi; }
set_password() {
	qb_have chpasswd || {
		echo "chpasswd is not installed" >&2
		return 1
	}
	printf '%s:%s\n' "$name" "$hash" | chpasswd -e
}

if [ "$state" = absent ]; then
	[ -z "$entry" ] || change "remove user $name" remove
	exit 0
fi
if [ -z "$entry" ]; then
	change "add user $name" add
	entry=$(in_file /etc/passwd "$name")
else
	[ -z "$uid" ] || modify -u "$uid" uid "$(field 3)"
	if [ -n "$group" ]; then
		want=$(gid_of "$group")
		modify -g "${want:-$group}" group "$(field 4)"
	fi
	[ -z "$comment" ] || modify -c "$comment" comment "$(field 5)"
	[ -z "$home" ] || modify -d "$home" home "$(field 6)"
	[ -z "$shell" ] || modify -s "$shell" shell "$(field 7)"
fi
if [ "$groups" != - ]; then
	now=" $(awk -F: -v n="$name" '{ k = split($4, m, ","); for (i = 1; i <= k; i++) if (m[i] == n) printf "%s ", $1 }' /etc/group)"
	for g in $groups; do
		case $now in
		*" $g "*) ;;
		*) change "add $name to group $g" join "$g" ;;
		esac
	done
	if [ "$append" = 0 ]; then
		for g in $now; do
			case " $groups " in
			*" $g "*) ;;
			*) change "remove $name from group $g" leave "$g" ;;
			esac
		done
	fi
fi
if [ -n "$hash" ]; then
	if [ ! -r /etc/shadow ]; then
		qb_fail "the password needs _become: /etc/shadow cannot be read" permission
	fi
	if [ "$(in_file /etc/shadow "$name" | cut -d : -f 2)" != "$hash" ]; then
		change "password of $name" set_password
	fi
fi
if [ -n "$entry" ]; then
	entry=$(in_file /etc/passwd "$name")
	qb_emit out uid "$(field 3)"
	qb_emit out gid "$(field 4)"
	qb_emit out home "$(field 6)"
fi
