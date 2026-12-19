# get: the content of PATH on standard output.
if [ ! -e "$1" ]; then
	qb_fail "$1: no such file" precondition
fi
cat -- "$1"
