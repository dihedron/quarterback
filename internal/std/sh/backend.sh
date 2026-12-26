# backend.sh: which init system the host runs.
backend=$(sr_os)
case $backend in
FreeBSD | OpenBSD | NetBSD) backend=$(printf '%s\n' "$backend" | tr '[:upper:]' '[:lower:]') ;;
*) backend= ;;
esac
if [ -n "$backend" ]; then
	:
elif [ -d /run/systemd/system ] && sr_have systemctl; then
	backend=systemd
elif sr_have rc-service; then
	backend=openrc
elif sr_have service || [ -d /etc/init.d ]; then
	backend=sysv
elif sr_have sv; then
	backend=runit
else
	sr_missing systemctl rc-service service sv
fi

known() {
	case $backend in
	systemd) systemctl cat -- "$1" >/dev/null 2>&1 ;;
	openrc | sysv) [ -e "/etc/init.d/$1" ] || [ -e "/usr/local/etc/rc.d/$1" ] || [ -e "/etc/rc.d/$1" ] ;;
	freebsd) [ -x "/etc/rc.d/$1" ] || [ -x "/usr/local/etc/rc.d/$1" ] ;;
	netbsd) [ -x "/etc/rc.d/$1" ] ;;
	openbsd) # 1 is a service that is off
		code=0
		rcctl get "$1" >/dev/null 2>&1 || code=$?
		[ "$code" -le 1 ]
		;;
	runit) [ -d "/etc/service/$1" ] || [ -d "/var/service/$1" ] || [ -d "/etc/sv/$1" ] ;;
	esac
}
active() {
	case $backend in
	systemd) systemctl is-active -q -- "$1" ;;
	runit) sv status "$1" 2>/dev/null | grep -q '^run' ;;
	*) sr_service "$1" status >/dev/null 2>&1 ;;
	esac
}
