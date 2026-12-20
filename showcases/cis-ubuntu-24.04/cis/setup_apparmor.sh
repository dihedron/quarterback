# AppArmor profiles marked unconfined. With "disable", those whose program is
# not there go out; with "enable", those whose program is there come back.

# list: "used FILE" or "unused FILE" for each of them. A path that is not plain
# (a name, a variable unknown here) counts as used.
list() { bash -s <<'EOF'
shopt -s nullglob
bin='{/usr/bin,/usr/sbin,/bin,/sbin}' home='{/root,/home/*}'
for f in *; do
	[ -f "$f" ] && grep -qE 'flags=.*unconfined' "$f" || continue
	state=unused
	while IFS= read -r p; do
		p=${p//'@{bin}'/$bin} p=${p//'@{HOME}'/$home} p=${p//'@{multiarch}'/*} p=${p// /?}
		case $p in
		*[!A-Za-z0-9/_{}*,.+?-]* | [!/{]*) state=used ;;
		*)
			eval "set -- $p"
			for x; do [ ! -x "$x" ] || [ -d "$x" ] || state=used; done
			;;
		esac
	done < <(sed -nE 's/^(profile +("[^"]*"|[^ ]+) +)?("[^"]*"|[^ ]+) +flags=.*/\3/p' "$f" | tr -d '"')
	echo "$state $f"
done
EOF
}

# unused, used: the files to take out and to put back
unused() { list | sed -n 's/^unused //p' | while read -r f; do [ -e "disable/$f" ] || echo "$f"; done; }
used() { list | sed -n 's/^used //p' | while read -r f; do [ ! -L "disable/$f" ] || echo "$f"; done; }

disable() { ln -s "/etc/apparmor.d/$1" disable/; apparmor_parser -R "$1" 2>/dev/null || :; }
enable() { rm "disable/$1"; apparmor_parser -r "$1"; }

todo() {
	case $1 in
	disable) unused ;;
	enable) used ;;
	esac
}

check() {
	cd /etc/apparmor.d
	[ -z "$(todo "$1")" ]
}

apply() {
	cd /etc/apparmor.d
	todo "$1" | while read -r f; do "$1" "$f"; done
}
