# boot_id: something that changes with every boot.
if [ -r /proc/sys/kernel/random/boot_id ]; then
	sr_emit out id "$(cat /proc/sys/kernel/random/boot_id)"
else
	sr_emit out id "$(sysctl -n kern.boottime)"
fi
