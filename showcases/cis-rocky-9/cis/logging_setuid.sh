# Prints every program that runs as somebody else.

findmnt -rno TARGET,OPTIONS -t ext4,xfs,btrfs | grep -v nosuid | cut -d ' ' -f 1 | while read -r fs; do
	find "$fs" -xdev -perm /6000 -type f
done | sort
