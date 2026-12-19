# backend.sh: which init system the host runs.
if [ -d /run/systemd/system ] && qb_have systemctl; then
	backend=systemd
elif qb_have rc-service; then
	backend=openrc
elif qb_have service || [ -d /etc/init.d ]; then
	backend=sysv
elif qb_have sv; then
	backend=runit
else
	qb_missing systemctl rc-service service sv
fi

known() {
	case $backend in
	systemd) systemctl cat -- "$1" >/dev/null 2>&1 ;;
	openrc | sysv) [ -e "/etc/init.d/$1" ] || [ -e "/usr/local/etc/rc.d/$1" ] || [ -e "/etc/rc.d/$1" ] ;;
	runit) [ -d "/etc/service/$1" ] || [ -d "/var/service/$1" ] || [ -d "/etc/sv/$1" ] ;;
	esac
}
active() {
	case $backend in
	systemd) systemctl is-active -q -- "$1" ;;
	runit) sv status "$1" 2>/dev/null | grep -q '^run' ;;
	*) qb_service "$1" status >/dev/null 2>&1 ;;
	esac
}
