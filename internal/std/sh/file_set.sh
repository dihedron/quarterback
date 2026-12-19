# file_set: ACTION PATH [ARGUMENTS]. The changes of the file operations that
# carry no content.
action=$1 path=$2
shift 2

# own MODE OWNER: the mode comes last, because chown clears setuid bits.
own() {
	if [ -n "$2" ]; then
		chown -- "$2" "$path" || qb_fail "cannot give $path to $2"
	fi
	if [ -n "$1" ]; then
		chmod -- "$1" "$path" || qb_fail "cannot change the mode of $path"
	fi
}

case $action in
directory) # MODE OWNER PARENTS
	if [ ! -d "$path" ]; then
		if [ "$3" = 1 ]; then
			mkdir -p -- "$path" || qb_fail "cannot make $path"
		else
			mkdir -- "$path" || qb_fail "cannot make $path"
		fi
		qb_label "$path" "$path"
		set -- "${1:-755}" "$2"
	fi
	own "$1" "$2"
	;;
attrs) # MODE OWNER
	own "$1" "$2"
	;;
link) # TARGET
	rm -f -- "$path"
	ln -s -- "$1" "$path" || qb_fail "cannot make the link $path"
	;;
absent) # RECURSE
	if [ "$1" = 1 ]; then
		rm -rf -- "$path" || qb_fail "cannot remove $path"
	elif [ -d "$path" ] && [ ! -L "$path" ]; then
		rmdir -- "$path" || qb_fail "cannot remove $path; recurse = True removes a directory with its content"
	else
		rm -f -- "$path" || qb_fail "cannot remove $path"
	fi
	;;
esac
