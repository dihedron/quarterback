# get: the content of PATH on standard output.
if [ ! -e "$1" ]; then
	sr_fail "$1: no such file" precondition
fi
cat -- "$1"
