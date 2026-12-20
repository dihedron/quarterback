# service.restart and service.reload: NAME ACTION
known "$1" || sr_fail "there is no service $1 on this host ($backend)" precondition
sr_service "$1" "$2" </dev/null >&2 || sr_fail "cannot $2 $1$(as_whom)"
sr_emit out backend "$backend"
