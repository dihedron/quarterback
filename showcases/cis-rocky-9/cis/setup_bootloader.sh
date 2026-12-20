# Every kernel, and those to come, start with the arguments given.

check() {
	for k in $(grubby --info=ALL | sed -n 's/^kernel="\(.*\)"/\1/p'); do
		for arg; do
			grubby --info="$k" | grep '^args=' | grep -qF -- "$arg"
		done
	done
	for arg; do grep '^GRUB_CMDLINE_LINUX=' /etc/default/grub | grep -qF -- "$arg"; done
}

apply() {
	grubby --update-kernel=ALL --args="$*"
	grep -q '^GRUB_CMDLINE_LINUX=' /etc/default/grub || echo 'GRUB_CMDLINE_LINUX=""' >>/etc/default/grub
	for arg; do
		if ! grep '^GRUB_CMDLINE_LINUX=' /etc/default/grub | grep -qF -- "$arg"; then
			tmp=$(mktemp /etc/default/grub.XXXXXX)
			if arg=$arg awk '
				/^GRUB_CMDLINE_LINUX="[^"]*"/ {
					i = index($0, "\"")
					rest = substr($0, i + 1)
					j = index(rest, "\"")
					sep = (j > 1 ? " " : "")
					$0 = substr($0, 1, i + j - 1) sep ENVIRON["arg"] substr(rest, j)
				}
				{ print }
			' /etc/default/grub >"$tmp"; then
				chmod --reference=/etc/default/grub "$tmp" 2>/dev/null || chmod 0644 "$tmp"
				mv -f "$tmp" /etc/default/grub
			else
				rm -f "$tmp"
				return 1
			fi
		fi
	done
}
