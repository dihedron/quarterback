# Other files that set the kernel parameters of the file $1 too: there they
# become comments. ufw writes net/ipv4 for net.ipv4.

# keys FILE: its parameters, as regular expressions.
keys() { sed -n 's/ = .*//p' "$1" | sed 's/[.]/[.\/]/g'; }

# others FILE: the files that set a parameter of FILE.
others() {
	for f in /etc/sysctl.conf /etc/sysctl.d/*.conf /etc/ufw/sysctl.conf; do
		[ -f "$f" ] && [ ! -L "$f" ] && [ "$f" != "$1" ] || continue
		if keys "$1" | sed 's/.*/^[[:space:]]*&[[:space:]]*=/' | grep -qEf - "$f"; then echo "$f"; fi
	done
}

check() {
	if others "$1" | grep -q .; then exit 1; fi
}

apply() {
	others "$1" | while read -r f; do
		for key in $(keys "$1"); do
			sed -i -E "s|^([[:space:]]*${key}[[:space:]]*=)|# cis: \1|" "$f"
		done
	done
}
