# check.sh PATH LINE: is LINE in the file at PATH?
path=$1 line=$2
if [ -f "$path" ] && grep -qxF -- "$line" "$path"; then
	sr_emit out sha256 "$(sr_sha256 "$path")"
else
	sr_changed true
	sr_diff "+$line"
fi
