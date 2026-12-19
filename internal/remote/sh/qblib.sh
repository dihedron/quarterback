# shellcheck shell=sh
# qblib: one vocabulary for scriptlets across distributions (spec section 10).
# The engine sends it ahead of every scriptlet. It needs the POSIX utilities
# of the target requirements only; anything else is tested first.
#
# Records go to file descriptor 3, the engine's end of standard output, so
# that they survive command substitution. A command that may leave a daemon
# behind must not inherit it: end it with 3>&-.

qb_have() { command -v "$1" >/dev/null 2>&1; }

# qb__rec TYPE KEY VALUE: the length is in bytes, because LC_ALL is C.
qb__rec() { printf '@@QB:%s %s %s %d\n%s\n' "$QB_NONCE" "$1" "$2" "${#3}" "$3" >&3; }

# qb_emit out KEY VALUE reports a result.
qb_emit() { qb__rec "$1" "$2" "$3"; }
qb_changed() { qb__rec changed - "${1:-true}"; }
qb_diff() { qb__rec diff - "$1"; }
qb_log() { qb__rec log - "$1"; }
qb_warn() { qb__rec warn - "$1"; }

# qb_fail MESSAGE [KIND] ends the scriptlet with an error.
qb_fail() {
	qb__rec fail "${2:-error}" "$1"
	case ${2:-error} in
	missing_tool) exit 3 ;;
	precondition) exit 4 ;;
	esac
	exit 1
}

qb_missing() { qb_fail "none of these tools is installed: $*" missing_tool; }

# qb_sha256 FILE prints the checksum.
qb_sha256() {
	if qb_have sha256sum; then
		set -- "$(sha256sum <"$1")"
	elif qb_have shasum; then
		set -- "$(shasum -a 256 <"$1")"
	elif qb_have openssl; then
		set -- "$(openssl dgst -sha256 -r <"$1")"
	elif qb_have busybox && busybox sha256sum </dev/null >/dev/null 2>&1; then
		set -- "$(busybox sha256sum <"$1")"
	elif qb_have sha256; then
		set -- "$(sha256 -q <"$1")"
	else
		qb_missing sha256sum shasum openssl busybox sha256
	fi
	[ -n "$1" ] || return 1
	printf '%s\n' "${1%%[ *]*}"
}

# qb_stat FILE prints "mode uid gid size", the mode in octal without a
# leading zero. It does not follow a symbolic link.
qb_stat() {
	if stat -c %a / >/dev/null 2>&1; then
		stat -c '%a %u %g %s' -- "$1"
	elif stat -f %Lp / >/dev/null 2>&1; then
		stat -f '%Mp%Lp %u %g %z' -- "$1" | sed 's/^0*\([0-7]\)/\1/'
	else
		# shellcheck disable=SC2012 # one known file, and only the first fields
		ls -ldn -- "$1" | awk '
			function bits(s, x, n) {
				n = 0
				if (substr(s, 1, 1) == "r") n += 4
				if (substr(s, 2, 1) == "w") n += 2
				if (index("xst", substr(s, 3, 1)) > 0) n += 1
				return n
			}
			{
				m = substr($1, 2, 9)
				s = 0
				if (index("sS", substr(m, 3, 1)) > 0) s += 4
				if (index("sS", substr(m, 6, 1)) > 0) s += 2
				if (index("tT", substr(m, 9, 1)) > 0) s += 1
				p = bits(substr(m, 1, 3)) bits(substr(m, 4, 3)) bits(substr(m, 7, 3))
				if (s > 0) p = s p
				sub(/^0+/, "", p)
				if (p == "") p = 0
				print p, $3, $4, $5
				exit
			}'
	fi
}

# qb_mktemp [-d] [DIR] makes a private file, or directory, and prints its path.
qb_mktemp() {
	qb__d=
	if [ "${1:-}" = -d ]; then
		qb__d=-d
		shift
	fi
	if qb_have mktemp; then
		# shellcheck disable=SC2086 # an option or nothing
		mktemp $qb__d "${1:-/tmp}/.qb.XXXXXXXXXX"
		return
	fi
	qb__t="${1:-/tmp}/.qb.$QB_NONCE.$$"
	qb__n=0
	while [ "$qb__n" -lt 100 ]; do
		if [ -n "$qb__d" ]; then
			(umask 077 && mkdir "$qb__t.$qb__n") 2>/dev/null
		else
			(umask 077 && set -C && : >"$qb__t.$qb__n") 2>/dev/null
		fi && {
			printf '%s\n' "$qb__t.$qb__n"
			return
		}
		qb__n=$((qb__n + 1))
	done
	return 1
}

# qb_dirname PATH prints the directory a file is in.
qb_dirname() {
	case $1 in
	*/*)
		qb__p=${1%/*}
		printf '%s\n' "${qb__p:-/}"
		;;
	*) echo . ;;
	esac
}

# qb_label FILE PATH gives FILE the SELinux label that PATH has, or that the
# policy wants there if nothing has it yet. Elsewhere it does nothing.
qb_label() {
	if ! qb_have selinuxenabled || ! selinuxenabled; then
		return 0
	fi
	if [ "$1" != "$2" ] && [ -e "$2" ]; then
		chcon --reference="$2" -- "$1" >&2 || qb_warn "cannot keep the SELinux label of $2"
	elif ! qb__l=$(matchpathcon -n "$2") || { [ "$qb__l" != "<<none>>" ] && ! chcon -- "$qb__l" "$1" >&2; }; then
		qb_warn "cannot set the SELinux label of $2"
	fi
}

# qb_replace NEW PATH puts NEW in the place of PATH, in one step. A file keeps
# the label of where it was made, so it is set first.
qb_replace() {
	qb_label "$1" "$2"
	mv -f -- "$1" "$2"
}

# qb_write_atomic PATH MODE [OWNER [SHA256]] replaces a file with standard
# input; readers see the old content or the new one. With a checksum, what
# arrived must match it.
qb_write_atomic() {
	if [ -d "$1" ]; then
		qb_fail "$1 is a directory" precondition
	fi
	qb__w=$(qb_mktemp "$(qb_dirname "$1")") || qb_fail "cannot write in the directory of $1"
	if cat >"$qb__w" &&
		{ [ -z "${4:-}" ] || [ "$(qb_sha256 "$qb__w")" = "$4" ]; } &&
		{ [ -z "${3:-}" ] || chown -- "$3" "$qb__w"; } &&
		chmod -- "$2" "$qb__w" &&
		qb_replace "$qb__w" "$1"; then
		return
	fi
	rm -f -- "$qb__w"
	qb_fail "cannot write $1"
}

# qb_fetch URL DEST downloads a file.
qb_fetch() {
	if qb_have curl; then
		curl -fsSL -o "$2" -- "$1"
	elif qb_have wget; then
		wget -q -O "$2" -- "$1"
	elif qb_have busybox && busybox wget --help >/dev/null 2>&1; then
		busybox wget -q -O "$2" -- "$1"
	else
		qb_missing curl wget
	fi
}

# qb_service NAME ACTION: start, stop, restart, reload or status.
qb_service() {
	if [ -d /run/systemd/system ] && qb_have systemctl; then
		systemctl "$2" -- "$1" 3>&-
	elif qb_have rc-service; then
		rc-service -- "$1" "$2" 3>&-
	elif qb_have service; then
		service "$1" "$2" 3>&-
	elif [ -x "/etc/init.d/$1" ]; then
		"/etc/init.d/$1" "$2" 3>&-
	elif qb_have sv; then
		case $2 in
		reload) sv hup "$1" 3>&- ;;
		*) sv "$2" "$1" 3>&- ;;
		esac
	else
		qb_missing systemctl rc-service service sv
	fi
}

# qb_pkg_manager prints the name of the package manager.
qb_pkg_manager() {
	for qb__m in apt-get dnf yum apk zypper pacman; do
		if qb_have "$qb__m"; then
			echo "$qb__m"
			return
		fi
	done
	qb_missing apt-get dnf yum apk zypper pacman
}
