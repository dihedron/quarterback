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
		grep '^GRUB_CMDLINE_LINUX=' /etc/default/grub | grep -qF -- "$arg" ||
			sed -i "s/^\(GRUB_CMDLINE_LINUX=\"[^\"]*\)\"/\1 $arg\"/" /etc/default/grub
	done
}
