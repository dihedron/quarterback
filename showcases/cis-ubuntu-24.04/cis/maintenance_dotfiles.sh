# Nobody else writes or reads the dot files of a user.

homes() { awk -F: '$3 >= 1000 && $3 < 65534 { print $6 }' /etc/passwd; }

check() {
	[ -z "$(homes | while read -r d; do find "$d" -maxdepth 1 -type f -name '.*' -perm /0137; done)" ]
}

apply() {
	homes | while read -r d; do
		find "$d" -maxdepth 1 -type f -name '.*' | while IFS= read -r f; do
			chmod u-x,g-wx,o-rwx "$f"
		done
	done
}
