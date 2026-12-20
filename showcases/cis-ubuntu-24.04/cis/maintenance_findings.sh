# Prints one line for each finding. It only looks: a wrong guess about an owner
# or a UID does more harm than the finding.

findmnt -rno TARGET -t ext4,xfs,btrfs | while read -r fs; do
	find "$fs" -xdev -type f -perm -0002 -printf 'world-writable file: %p\n'
	find "$fs" -xdev -type d -perm -0002 ! -perm -1000 -printf 'world-writable directory without sticky bit: %p\n'
	find "$fs" -xdev \( -nouser -o -nogroup \) -printf 'no owner or group: %p\n'
done
awk -F: '$3 == 0 && $1 != "root" { print "UID 0: " $1 }' /etc/passwd
awk -F: '$2 == "" { print "no password needed: " $1 }' /etc/shadow
cut -d : -f 3 /etc/passwd | sort | uniq -d | sed 's/^/UID used twice: /'
cut -d : -f 1 /etc/passwd | sort | uniq -d | sed 's/^/user name used twice: /'
cut -d : -f 3 /etc/group | sort | uniq -d | sed 's/^/GID used twice: /'
grep -rlE '^[^#]*NOPASSWD' /etc/sudoers /etc/sudoers.d | sed 's/^/sudo without a password (5.2.4): /'
n=$(aa-status --json | grep -o '"unconfined"' | wc -l)
[ "$n" = 0 ] || echo "AppArmor profiles marked unconfined (1.3.1): $n"
