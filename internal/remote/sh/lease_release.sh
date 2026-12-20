# lease_release: RUN_ID DIR. Removes the lease if it is still this run's: one
# that has expired may be changing hands.
dir=$2
if [ -f "$dir/holder" ]; then
	IFS=' ' read -r expires run _ <"$dir/holder" || :
	if [ "$run" = "$1" ] && [ "$expires" -gt "$(date +%s)" ]; then
		# in one step, so that nobody sees half of it
		mv -- "$dir" "$dir.$SR_NONCE"
		# somebody who still wants it may be writing in there
		for _ in 1 2 3 4 5; do
			! rm -rf -- "$dir.$SR_NONCE" 2>/dev/null || break
		done
	fi
fi
