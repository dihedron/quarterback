# Unloads the kernel modules given, unless something uses them.

check() {
	for m; do
		if grep -q "^$(printf %s "$m" | tr - _) .* 0 - " /proc/modules; then exit 1; fi
	done
}

apply() {
	for m; do modprobe -r "$m" || :; done
}
