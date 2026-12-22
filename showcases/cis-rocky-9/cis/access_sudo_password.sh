# Takes NOPASSWD out of the rules of sudo. The old rules come back after 2
# minutes, unless the course stops the timer.

check() {
	if grep -rqE '^[^#]*NOPASSWD' /etc/sudoers /etc/sudoers.d; then exit 1; fi
}

apply() {
	umask 077
	tar -C / -cf /root/cis-sudoers.tar etc/sudoers etc/sudoers.d
	systemd-run -q --on-active=2min --unit=cis-sudo-undo tar -C / -xpf /root/cis-sudoers.tar
	grep -rlE '^[^#]*NOPASSWD' /etc/sudoers /etc/sudoers.d | while read -r f; do
		sed -i -E '/^[^#]/s/NOPASSWD[[:space:]]*:[[:space:]]*//g' "$f"
	done
	visudo -cq
}
