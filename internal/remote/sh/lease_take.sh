# lease_take: RUN_ID CONTROLLER SECONDS DIR. Takes or renews the lease of this
# host (spec section 10). The clock is the target's, for every controller.
#
# DIR/holder says who has the lease and until when. Whoever wants a lease that
# is free or expired must first make DIR/next.EXPIRY.RUN, named after the
# holder it replaces: mkdir is atomic, so one controller gets each succession.
dir=$4
now=$(date +%s)

# holder: "EXPIRY RUN CONTROLLER"; none reads as one that expired long ago
read_holder() {
	expires=0 run=none who=nobody
	if [ -f "$dir/holder" ] && [ ! -L "$dir/holder" ]; then
		IFS=' ' read -r expires run who <"$dir/holder" || :
	fi
	case $expires in
	'' | *[!0-9]* | ????????????*) expires=0 ;;
	esac
	case $run$who in
	'' | *[!A-Za-z0-9@._-]*) run=unknown who=unknown ;;
	esac
}

write_holder() {
	printf '%s %s %s\n' "$((now + $3))" "$1" "$2" >"$dir/holder.new"
	mv -f -- "$dir/holder.new" "$dir/holder"
}

mkdir -m 755 "$dir" 2>/dev/null || :
read_holder
if [ "$run" != "$1" ] && [ "$expires" -gt "$now" ]; then
	qb_fail "leased by run $run of $who for another $((expires - now)) seconds" host_leased
fi
# Never write in a directory that another user made: its files may be links.
if [ -L "$dir" ] || [ ! -d "$dir" ] || [ "$(qb_stat "$dir" | cut -d ' ' -f 2)" != "$(id -u)" ]; then
	qb_fail "the lease cannot be taken: $dir belongs to another user; remove it if no run uses it" host_leased
fi
# Renewal; one that comes too late competes with the others.
if [ "$run" = "$1" ] && [ "$expires" -gt "$((now + 10))" ]; then
	write_holder "$@"
	qb_emit out state renewed
	exit 0
fi
old="$expires $run"
claim="$dir/next.$expires.$run"
if ! mkdir "$claim" 2>/dev/null; then
	qb_fail "another controller is taking the lease; if none is, remove $dir" host_leased
fi
# the directory may have been released and made again since it was read
was=$who
read_holder
if [ "$expires $run" != "$old" ]; then
	rmdir "$claim" 2>/dev/null || :
	qb_fail "leased by run $run of $who" host_leased
fi
write_holder "$@"
if [ "$run" = none ] || [ "$run" = "$1" ]; then
	qb_emit out state taken
else
	qb_emit out state expired
	qb_emit out holder "$run of $was"
fi
