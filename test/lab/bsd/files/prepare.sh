#!/bin/sh
# Prepares a BSD of the lab, as root: the user deploy with the lab's key, doas,
# and the service lab. image.py puts the key in and runs it over SSH.
set -eu
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/usr/pkg/sbin:/usr/pkg/bin
export PATH

case $(uname -s) in
FreeBSD)
	ASSUME_ALWAYS_YES=yes pkg install -q doas
	pw useradd deploy -m -s /bin/sh
	conf=/usr/local/etc/doas.conf rc=/usr/local/etc/rc.d/lab
	;;
OpenBSD)
	useradd -m -s /bin/sh deploy
	conf=/etc/doas.conf rc=/etc/rc.d/lab
	;;
NetBSD)
	PKG_PATH=https://cdn.NetBSD.org/pub/pkgsrc/packages/NetBSD/$(uname -p)/$(uname -r)/All
	export PKG_PATH
	pkg_add doas
	useradd -m -s /bin/sh deploy
	conf=/usr/pkg/etc/doas.conf rc=/etc/rc.d/lab
	;;
esac
mkdir -p /home/deploy/.ssh
echo '@KEY@' >/home/deploy/.ssh/authorized_keys
chown -R deploy /home/deploy/.ssh
chmod 700 /home/deploy/.ssh
mkdir -p "$(dirname "$conf")" # /usr/pkg/etc is not there yet
echo 'permit nopass deploy' >"$conf"
chmod 600 "$conf"

if [ "$(uname -s)" = OpenBSD ]; then
	cat >"$rc" <<-'EOF'
		#!/bin/ksh
		daemon="/bin/sleep"
		daemon_flags="999999"
		. /etc/rc.d/rc.subr
		rc_bg=YES
		rc_reload() { true; }
		rc_cmd $1
	EOF
else
	cat >"$rc" <<-'EOF'
		#!/bin/sh
		# PROVIDE: lab
		# REQUIRE: DAEMON
		. /etc/rc.subr
		name=lab
		rcvar=lab_enable
		pidfile=/var/run/lab.pid
		procname=/bin/sleep
		start_cmd="lab_start"
		extra_commands="reload"
		reload_cmd="true"
		lab_start() {
			/bin/sleep 999999 </dev/null >/dev/null 2>&1 &
			echo $! >"$pidfile"
		}
		load_rc_config "$name"
		: "${lab_enable:=NO}"
		run_rc_command "$1"
	EOF
	# NetBSD names the switch as the service
	[ "$(uname -s)" = FreeBSD ] || sed -i.orig -e 's/^rcvar=.*/rcvar=lab/' -e 's/lab_enable/lab/' "$rc"
	rm -f "$rc.orig"
fi
chmod 755 "$rc"
