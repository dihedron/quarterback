# wait_text: PATH BYTES. The end of the file on standard output.
[ -f "$1" ] || qb_fail "$1 does not exist" timeout
tail -c "$2" <"$1"
