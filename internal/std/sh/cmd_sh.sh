# cmd.sh: runs in DIR ("$1") the script that follows it, with the arguments
# after DIR as its own.
if [ -n "$1" ]; then
	cd -- "$1" || exit 4
fi
shift
