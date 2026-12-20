# The kernel has the parameters of the file $1.

check() {
	grep -v '^#' "$1" | while read -r key _ value; do
		[ "$(sysctl -n "$key")" = "$value" ] || exit 1
	done
}

apply() {
	sysctl -q -p "$1"
}
