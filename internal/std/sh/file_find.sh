# file_find: ROOT TYPE GLOB DAYS BYTES. Paths on standard output, each ended by
# a NUL.
root=$1 type=$2 glob=$3 days=$4 bytes=$5
if [ ! -d "$root" ]; then
	qb_fail "$root is not a directory" precondition
fi
set --
case $type in
file) set -- -type f ;;
directory) set -- -type d ;;
link) set -- -type l ;;
esac
if [ -n "$glob" ]; then
	set -- "$@" -name "$glob"
fi
if [ "$days" -gt 0 ]; then
	set -- "$@" -mtime "+$((days - 1))"
fi
if [ "$bytes" -gt 0 ]; then
	set -- "$@" -size "+$((bytes - 1))c"
fi
find "$root" "$@" -exec printf '%s\0' {} +
