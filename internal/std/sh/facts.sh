# facts.gather: SUBSETS... Raw answers; the plugin reads them.
for subset; do
	case $subset in
	os)
		qb_emit out uname "$(uname -s)
$(uname -r)
$(uname -m)
$(uname -n)"
		if [ -r /etc/os-release ]; then
			qb_emit out os_release "$(cat /etc/os-release)"
		fi
		;;
	hardware)
		qb_emit out cpus "$(getconf _NPROCESSORS_ONLN 2>/dev/null || getconf NPROCESSORS_ONLN 2>/dev/null || echo 0)"
		if [ -r /proc/meminfo ]; then
			qb_emit out memory_kb "$(awk '$1 == "MemTotal:" { print $2; exit }' /proc/meminfo)"
		else
			qb_emit out memory_kb "$(($(sysctl -n hw.physmem 2>/dev/null || echo 0) / 1024))"
		fi
		;;
	net)
		qb_emit out fqdn "$(hostname -f 2>/dev/null || uname -n)"
		if qb_have ip; then
			qb_emit out addresses "$(ip -o addr show)"
		elif qb_have ifconfig; then
			qb_emit out addresses "$(ifconfig -a | awk '
				/^[^ \t]/ { i = $1; sub(/:$/, "", i) }
				$1 == "inet" || $1 == "inet6" { a = $2; sub(/^addr:/, "", a); sub(/%.*/, "", a); print "0: " i " " $1 " " a }')"
		else
			qb_warn "facts: neither ip nor ifconfig is installed: no addresses"
		fi
		;;
	mounts)
		qb_emit out df "$(df -kP 2>/dev/null || :)"
		if [ -r /proc/mounts ]; then
			qb_emit out mounts "$(cat /proc/mounts)"
		fi
		;;
	packages)
		# shellcheck disable=SC2016 # the braces are for dpkg-query
		if qb_have dpkg-query; then
			qb_emit out packages "$(dpkg-query -W -f '${Status}\t${Package} ${Version}\n' | sed -n 's/^[a-z-]* ok installed\t//p')"
		elif qb_have rpm; then
			qb_emit out packages "$(rpm -qa --qf '%{NAME} %{VERSION}-%{RELEASE}\n')"
		elif qb_have apk; then
			qb_emit out packages "$(apk info -v 2>/dev/null | sed 's/-\([^-]*-r[0-9]*\)$/ \1/')"
		elif qb_have pacman; then
			qb_emit out packages "$(pacman -Q)"
		else
			qb_warn "facts: no package database that can be read"
		fi
		;;
	services)
		if [ -d /run/systemd/system ]; then
			# a unit that is not in use is not among the loaded ones
			qb_emit out services "$({
				systemctl list-unit-files --type=service --no-legend --no-pager | awk '$1 !~ /@\.service$/ { print $1, "stopped" }'
				systemctl list-units --type=service --state=active --plain --no-legend --no-pager | awk '{ print $1, "started" }'
			} | sed 's/\.service / /')"
		elif qb_have rc-service; then
			qb_emit out services "$(for s in $(rc-service -l); do
				if rc-service "$s" status >/dev/null 2>&1 3>&-; then echo "$s started"; else echo "$s stopped"; fi
			done)"
		else
			qb_warn "facts: services are listed for systemd and OpenRC only"
		fi
		;;
	esac
done
