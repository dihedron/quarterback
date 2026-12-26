# system.hostname: NAME
want=$1
have=$(uname -n)
os=$(sr_os)
case $os in
FreeBSD | NetBSD) file=/etc/rc.conf ;;
OpenBSD) file=/etc/myname ;;
*) file=/etc/hostname ;;
esac
# kept_name prints the name that the next boot sets.
kept_name() {
	case $os in
	FreeBSD) # as the boot reads it: a file of its own wins over rc.conf
		(
			set +eu
			hostname=
			# shellcheck source=/dev/null
			. /etc/rc.subr
			load_rc_config hostname
			printf '%s\n' "$hostname"
		) 2>/dev/null
		;;
	NetBSD) sed -n "s/^hostname=[\"']\{0,1\}\([^\"' #]*\).*/\1/p" "$file" | tail -n 1 ;;
	*) if [ -f "$file" ]; then sed -n '/^[^#]/{p;q;}' "$file"; fi ;;
	esac
}
keep() {
	case $os in
	FreeBSD)
		if [ -f /etc/rc.conf.d/hostname ]; then # cloud images have it
			sysrc -f /etc/rc.conf.d/hostname hostname="$want"
		else
			sysrc hostname="$want"
		fi
		;;
	NetBSD) { sed '/^hostname=/d' "$file" && printf 'hostname=%s\n' "$want"; } | sr_write_atomic "$file" 644 ;;
	*) printf '%s\n' "$want" >"$file" ;; # not by renaming: in a container it is a mount
	esac
}
kept=$(kept_name)
put() {
	if [ -d /run/systemd/system ] && sr_have hostnamectl; then
		hostnamectl set-hostname "$want" || return 1
	elif sr_have hostname; then
		hostname "$want" || return 1
	else
		printf '%s\n' "$want" >/proc/sys/kernel/hostname || return 1
	fi
	[ "$(kept_name)" = "$want" ] || keep
}
if [ "$have" != "$want" ]; then
	need_root "setting the host name"
	change "hostname: $have -> $want" put
elif [ "$kept" != "$want" ]; then
	need_root "setting the host name"
	change "$file: $kept -> $want" put
fi
