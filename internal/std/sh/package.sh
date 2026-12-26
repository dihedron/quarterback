# pkg.package: NAME STATE VERSION UPDATE_CACHE
name=$1 state=$2 version=$3 update=$4
pm=$(sr_pkg_manager)
export DEBIAN_FRONTEND=noninteractive ASSUME_ALWAYS_YES=yes
# OpenBSD's names: STEM, STEM--FLAVOUR or STEM%BRANCH
stem=${name%%--*}
stem=${stem%%%*}

# installed prints the version installed, if any.
installed() {
	# shellcheck disable=SC2016 # the braces are for dpkg-query
	case $pm in
	apt-get) dpkg-query -W -f '${Status} ${Version}\n' "$name" 2>/dev/null | sed -n 's/^[a-z-]* ok installed //p' ;;
	dnf | yum | zypper) rpm -q --qf '%{VERSION}-%{RELEASE}\n' "$name" 2>/dev/null | sed '/ not installed/d' | tail -n 1 ;;
	apk) apk info -e -v "$name" 2>/dev/null | sed -n "s/^$(printf '%s' "$name" | sed 's/[].[*^$/]/\\&/g')-\([0-9]\)/\1/p" ;;
	pacman) pacman -Q "$name" 2>/dev/null | cut -d ' ' -f 2 ;;
	pkg) pkg -N >/dev/null 2>&1 && pkg query %v "$name" 2>/dev/null ;;
	pkg_add) pkg_info -e "$stem-*" 2>/dev/null | sed 's/^inst://' | while read -r p; do
		v=${p#"$stem"-}
		case $name in
		*--*) case "$v-" in *"-${name#*--}-") ;; *) [ "${name#*--}" = "" ] && [ "${v#*-}" = "$v" ] || continue ;; esac ;;
		*%*) case $v in "${name#*%}"*) ;; *) continue ;; esac ;;
		esac
		echo "${v%%-*}"
		break
	done ;;
	pkgin)
		p=$(pkg_info -E "$name" 2>/dev/null) || return 0
		echo "${p##*-}"
		;;
	esac || :
}

# matches HAVE: the version wanted, or a build of it ("1.2" is "1.2-3").
matches() {
	case $1 in
	"$version" | "$version"[-+~]*) return 0 ;;
	esac
	case $pm:$1 in
	pkg:"$version"[_,]* | pkg_add:"$version"p[0-9]* | pkgin:"$version"nb[0-9]*) return 0 ;;
	esac
	return 1
}

# outdated succeeds when the repositories have something newer.
outdated() {
	case $pm in
	apt-get)
		c=$(apt-cache policy "$name" | sed -n 's/^  Candidate: //p')
		[ -n "$c" ] && [ "$c" != "(none)" ] && [ "$c" != "$(installed)" ]
		;;
	dnf | yum)
		code=0
		"$pm" -q check-update "$name" >/dev/null 2>&1 || code=$?
		[ "$code" = 100 ]
		;;
	apk) [ -n "$(apk version -q -l '<' "$name" 2>/dev/null)" ] ;;
	zypper) zypper -n -q list-updates 2>/dev/null | awk -F '|' -v n="$name" '{ gsub(/ /, "", $3) } $3 == n { f = 1 } END { exit !f }' ;;
	pacman) pacman -Qu "$name" >/dev/null 2>&1 ;;
	pkg) [ -n "$(pkg version -q -U -R -n "$name" -l '<' 2>/dev/null)" ] ;;
	pkg_add) pkg_add -I -n -u "$stem" 2>&1 | grep -q -e '->' ;;
	pkgin) pkgin -p search "^$name-[0-9]" 2>/dev/null | n="$name" awk -F ';' '{ p = $1; sub(/-[^-]*$/, "", p) } p == ENVIRON["n"] && $2 == "<" { f = 1 } END { exit !f }' ;;
	esac
}

refresh() {
	case $pm in
	apt-get) apt-get -q -o DPkg::Lock::Timeout=120 update ;;
	dnf | yum) "$pm" -q makecache ;;
	apk) apk update -q ;;
	zypper) zypper -n -q refresh ;;
	pacman) pacman -Sy --noconfirm ;;
	pkg) pkg update -q ;;
	pkg_add) ;; # it has no lists
	pkgin) pkgin -y update ;;
	esac
}

get() {
	case $pm in
	apt-get)
		what=$name
		if [ -n "$version" ]; then
			v=$(apt-cache madison "$name" | awk -F '|' '{ gsub(/ /, "", $2); print $2 }' | while read -r v; do
				if matches "$v"; then
					echo "$v"
					break
				fi
			done)
			[ -n "$v" ] || return 1
			what="$name=$v"
		fi
		apt-get -y -q -o Dpkg::Options::=--force-confold -o DPkg::Lock::Timeout=120 --allow-downgrades install -- "$what"
		;;
	dnf | yum)
		"$pm" -y -q install "$name${version:+-$version}" || return 1
		if [ "$state" = latest ]; then
			"$pm" -y -q update "$name"
		elif [ -n "$version" ] && ! matches "$(installed)"; then
			"$pm" -y -q downgrade "$name-$version"
		fi
		;;
	apk)
		case $version in
		'') apk add -q -u "$name" ;;
		*-r[0-9]*) apk add -q "$name=$version" ;;
		*) apk add -q "$name~$version" ;;
		esac
		;;
	zypper) zypper -n -q install --oldpackage -- "$name${version:+=$version}" ;;
	pacman) pacman -S --noconfirm "$name" ;;
	pkg) pkg install -y -q "$name" ;;
	pkg_add) if [ -n "$(installed)" ]; then pkg_add -I -u "$stem"; else pkg_add -I "$name" && [ -n "$(installed)" ]; fi ;;
	pkgin) pkgin -y install "$name" ;;
	esac
}

# install tries once more with fresh lists: those of a new machine are often
# old or missing.
install() {
	if [ "$update" = 1 ]; then
		refresh && get
	else
		get || { refresh && get; }
	fi
}
remove() {
	case $pm in
	apt-get) apt-get -y -q -o DPkg::Lock::Timeout=120 remove -- "$name" ;;
	dnf | yum) "$pm" -y -q remove "$name" ;;
	apk) apk del -q "$name" ;;
	zypper) zypper -n -q remove -- "$name" ;;
	pacman) pacman -R --noconfirm "$name" ;;
	pkg) pkg delete -y -q "$name" ;;
	pkg_add) pkg_delete -I "$stem" ;;
	pkgin) pkg_delete "$name" ;;
	esac
}
# get_pkgin: NetBSD's base system has only pkg_add, which finds no newer versions.
get_pkgin() {
	PKG_PATH="https://cdn.NetBSD.org/pub/pkgsrc/packages/NetBSD/$(uname -p)/$(uname -r)/All" pkg_add pkgin
}

have=$(installed)
# wanted MESSAGE COMMAND: every change of packages needs root.
wanted() {
	need_root "changing packages"
	case $pm in pacman | pkg | pkg_add | pkgin) one=1 ;; *) one=0 ;; esac
	if [ "$one" = 1 ] && [ -n "$version" ]; then
		sr_fail "$pm installs the version of its repositories only, not $name $version" precondition
	fi
	if [ "$pm" = pkgin ] && [ "$state" != absent ] && ! sr_have pkgin; then
		change "pkgin: absent -> present" get_pkgin
	fi
	change "$@"
}
case $state in
absent) [ -z "$have" ] || wanted "$name: $have -> absent" remove ;;
present)
	if [ -z "$have" ]; then
		wanted "$name: absent -> ${version:-present}" install
	elif [ -n "$version" ] && ! matches "$have"; then
		wanted "$name: $have -> $version" install
	fi
	;;
latest)
	if [ -z "$have" ]; then
		wanted "$name: absent -> latest" install
	elif [ "$pm" = pkgin ] && ! sr_have pkgin; then
		wanted "$name: $have -> latest" install # only pkgin knows what is newer
	else
		if [ "$update" = 1 ] && [ "$mode" = apply ]; then
			need_root "refreshing the lists of packages"
			refresh </dev/null >&2 3>&- || sr_fail "cannot refresh the lists of packages"
		fi
		if outdated; then
			wanted "$name: $have -> latest" install
		fi
	fi
	;;
esac
if [ "$mode" = apply ]; then
	have=$(installed)
	if [ "$state" = absent ]; then
		[ -z "$have" ] || sr_fail "$name is still installed"
	elif [ -z "$have" ]; then
		sr_fail "$name is not installed, although $pm reported no error"
	elif [ -n "$version" ] && ! matches "$have"; then
		sr_fail "$name is at $have, not at $version"
	fi
fi
sr_emit out version "$have"
sr_emit out manager "$pm"
