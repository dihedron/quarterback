# No AppArmor profile only complains.

check() {
	if aa-status --json | grep -q '"complain"'; then exit 1; fi
}

apply() {
	grep -lE 'flags=\([^)]*complain' /etc/apparmor.d/* 2>/dev/null | while read -r f; do
		[ -e "/etc/apparmor.d/disable/${f##*/}" ] || aa-enforce "$f"
	done
}
