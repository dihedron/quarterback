# wait_path: PATH. Fails unless it exists.
[ -e "$1" ] || sr_fail "$1 does not exist" timeout
