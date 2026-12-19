# wait_path: PATH. Fails unless it exists.
[ -e "$1" ] || qb_fail "$1 does not exist" timeout
