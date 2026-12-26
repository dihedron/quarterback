# file_unpack: ARCHIVE DEST FORMAT STRIP [KEEP]. The archive is a copy, which
# is removed, unless KEEP is 1: an archive that was on the host already.
archive=$1 dest=$2 format=$3 strip=$4 keep=${5:-}
sr_trusted_parent "$dest/."
work=
if [ "$keep" = 1 ]; then
	trap 'rm -rf -- "$work"' EXIT
else
	trap 'rm -rf -- "$archive" "$work"' EXIT
fi
need() { sr_have "$1" || sr_missing "$1"; }
case $format in
zip)
	need unzip
	unzip -q -o "$archive" -d "$dest" >&2 || sr_fail "cannot unpack the archive"
	exit 0
	;;
tar) tool="cat" ;;
gz) tool="gzip -dc" ;;
bz2) tool="bzip2 -dc" ;;
xz) tool="xz -dc" ;;
zst) tool="zstd -dcq" ;;
esac
need "${tool%% *}"
need tar
# apart from tar, so that a damaged archive is noticed before anything is written;
# unpacked in a private directory so nothing in dest can plant a link or read it
work=$(sr_mktemp -d) || sr_fail "cannot make a temporary directory"
# shellcheck disable=SC2086 # a tool and its options
(umask 077 && $tool <"$archive" >"$work/archive.tar") || sr_fail "cannot decompress the archive"
if [ "$strip" -gt 0 ] && [ "$(sr_os)" = OpenBSD ]; then
	# its tar cannot strip: unpack in private, and copy what is below
	mkdir "$work/tree"
	tar -xof "$work/archive.tar" -C "$work/tree" >&2 || sr_fail "cannot unpack the archive"
	# shellcheck disable=SC2016 # for the inner shell
	find "$work/tree" -mindepth "$strip" -maxdepth "$strip" -type d -exec sh -c '
		dest=$1
		shift
		for d; do
			cd "$d" || exit 1
			set --
			for f in * .[!.]* ..?*; do
				if [ -e "$f" ] || [ -L "$f" ]; then set -- "$@" "./$f"; fi
			done
			[ "$#" = 0 ] || tar -cf - "$@" | tar -xof - -C "$dest" || exit 1
		done' - "$dest" {} + >&2 || sr_fail "cannot unpack the archive"
	exit 0
fi
set -- -xof "$work/archive.tar" -C "$dest"
if [ "$strip" -gt 0 ]; then
	set -- "$@" --strip-components "$strip"
fi
tar "$@" >&2 || sr_fail "cannot unpack the archive"
