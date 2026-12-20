# facts.getent: DB KEY. The entry, as the database has it.
if sr_have getent; then
	code=0
	line=$(getent "$1" "$2") || code=$?
	case $code in
	0 | 2) ;;
	*) sr_fail "getent $1 $2: exit code $code" ;;
	esac
else
	case $1 in
	passwd | group) line=$(k="$2" awk -F: '$1 == ENVIRON["k"] || $3 == ENVIRON["k"] { print; exit }' "/etc/$1") ;;
	hosts | services | protocols) line=$(k="$2" awk '{ sub(/#.*/, ""); for (i = 1; i <= NF; i++) if ($i == ENVIRON["k"]) { print; exit } }' "/etc/$1") ;;
	*) sr_missing getent ;;
	esac
fi
sr_emit out line "$(printf '%s\n' "$line" | sed -n 1p)"
