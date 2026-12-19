# reboot: after a moment, so that this scriptlet can end.
tool=
for t in systemctl shutdown reboot; do
	if qb_have "$t"; then
		tool=$t
		break
	fi
done
case $tool in
systemctl) if [ -d /run/systemd/system ]; then set -- systemctl reboot; else set -- reboot; fi ;;
shutdown) set -- shutdown -r now ;;
reboot) set -- reboot ;;
*) qb_missing systemctl shutdown reboot ;;
esac
qb_have "$1" || qb_missing "$1"
(
	trap '' HUP
	sleep 1
	"$@"
) </dev/null >/dev/null 2>&1 3>&- &
