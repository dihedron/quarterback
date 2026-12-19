# The feature probe: the path of each tool named that is installed.
for tool; do
	if path=$(command -v "$tool" 2>/dev/null); then
		qb_emit out "$tool" "$path"
	fi
done
