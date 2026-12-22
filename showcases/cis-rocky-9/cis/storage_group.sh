# The volume group cis, on the empty disk $1.

check() {
	vgs cis
}

apply() {
	if [ -n "$(wipefs -n "$1")" ] || [ -n "$(lsblk -nro MOUNTPOINTS "$1" | tr -d '[:space:]')" ]; then
		sr_fail "$1 is not empty: this course does not erase disks" precondition
	fi
	pvcreate -q "$1"
	vgcreate -q cis "$1"
}
