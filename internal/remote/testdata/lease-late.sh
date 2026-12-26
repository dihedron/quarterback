sr_stat() {
	mv "$dir" "$dir.gone" && mkdir "$dir" && : >"$dir/next.0.none"
	echo "755 $(id -u) 0 0"
}
