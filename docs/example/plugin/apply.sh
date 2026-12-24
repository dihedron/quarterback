# apply.sh PATH LINE: add LINE at the end of the file at PATH.
path=$1 line=$2
mode=644
if [ -f "$path" ]; then
	mode=$(sr_stat "$path" | cut -d' ' -f1)
fi
{
	if [ -f "$path" ]; then
		cat -- "$path"
	fi
	printf '%s\n' "$line"
} | sr_write_atomic "$path" "$mode"
sr_emit out sha256 "$(sr_sha256 "$path")"
