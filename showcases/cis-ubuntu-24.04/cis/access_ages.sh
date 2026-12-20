# Ages of the passwords there are: login.defs is for new users only, and an
# account without a password has no age.
# $1: the days before a password can change again.

check() {
	awk -F: -v min="$1" '$2 ~ /^\$/ && ($5 == "" || $5 > 365 || $4 < min || $7 == "" || $7 > 45) { exit 1 }' /etc/shadow
}

apply() {
	awk -F: '$2 ~ /^\$/ { print $1 }' /etc/shadow | while read -r u; do
		chage --maxdays 365 --mindays "$1" --warndays 7 --inactive 45 "$u"
	done
}
