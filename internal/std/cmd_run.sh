# cmd.run: the arguments are the command, "$1" the directory to run it in.
dir=$1
shift
if [ -n "$dir" ]; then
	cd -- "$dir" || exit 4
fi
# a daemon it starts must not hold the records' descriptor
exec "$@" 3>&-
