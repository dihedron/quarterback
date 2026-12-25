# AppArmor profiles marked unconfined. With "disable", those whose program is
# not there go out; with "enable", those whose program is there come back.

# list: "used FILE" or "unused FILE" for each of them. A path that is not plain
# (a name, a variable unknown here) counts as used.
list() { bash -s <<'EOF'
shopt -s nullglob
bin='{/usr/bin,/usr/sbin,/bin,/sbin}' home='{/root,/home/*}'
# expand: the paths a pattern stands for, as bash would expand it: its braces
# first, nested ones included, then its globs. done is a prefix already read.
expand() {
	local done=$1 s=$2 i c d=0 start=-1 end=-1 cur= a pre post
	local -a alts=()
	for ((i = 0; i < ${#s}; i++)); do
		c=${s:i:1}
		if [ "$c" = "{" ]; then
			[ $d -eq 0 ] && start=$i
			d=$((d + 1))
		elif [ "$c" = "}" ] && [ $d -gt 0 ]; then
			d=$((d - 1))
			[ $d -eq 0 ] && { end=$i; break; }
		fi
	done
	if [ $end -lt 0 ]; then
		for x in $done$s; do printf '%s\n' "$x"; done
		return
	fi
	pre=${s:0:start} post=${s:end+1} d=0
	for ((i = start + 1; i < end; i++)); do
		c=${s:i:1}
		case $c in
		"{") d=$((d + 1)) cur+=$c ;;
		"}") d=$((d - 1)) cur+=$c ;;
		",") if [ $d -eq 0 ]; then alts+=("$cur") cur=; else cur+=$c; fi ;;
		*) cur+=$c ;;
		esac
	done
	alts+=("$cur")
	if [ ${#alts[@]} -eq 1 ]; then # {a} is no list: bash keeps it
		expand "$done$pre{${alts[0]}}" "$post"
		return
	fi
	for a in "${alts[@]}"; do expand "$done" "$pre$a$post"; done
}
for f in *; do
	[ -f "$f" ] && grep -qE 'flags=.*unconfined' "$f" || continue
	state=unused
	while IFS= read -r p; do
		p=${p//'@{bin}'/$bin} p=${p//'@{HOME}'/$home} p=${p//'@{multiarch}'/*} p=${p// /?}
		case $p in
		*[!A-Za-z0-9/_{}*,.+?-]* | [!/{]*) state=used ;;
		*)
			while IFS= read -r x; do
				[ ! -x "$x" ] || [ -d "$x" ] || state=used
			done < <(expand "" "$p")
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

take_out() { ln -s "/etc/apparmor.d/$1" disable/; apparmor_parser -R "$1" 2>/dev/null || :; }
put_back() { rm "disable/$1"; apparmor_parser -r "$1"; }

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
	todo "$1" | while read -r f; do
		case $1 in
		disable) take_out "$f" ;;
		enable) put_back "$f" ;;
		esac
	done
}
