# Copies /home and /var as one tree, with the new volumes mounted inside it.
# Arguments: VOLUME=MOUNT-POINT.

for s in rsyslog cron unattended-upgrades packagekit; do systemctl stop "$s" 2>/dev/null || :; done
journalctl --relinquish-var
root=$(mktemp -d /run/cis.XXXXXX)
for arg; do
	mkdir -p "$root${arg#*=}"
	mount "/dev/cis/${arg%%=*}" "$root${arg#*=}"
done
code=0
tar -C / --one-file-system --acls --xattrs -cf - home var | tar -C "$root" --acls --xattrs --numeric-owner -xpf - || code=$?
chmod 0700 "$root/var/log/audit"
sync
umount -R "$root/var" "$root/home"
rmdir "$root/var" "$root/home" "$root"
[ "$code" = 0 ]
