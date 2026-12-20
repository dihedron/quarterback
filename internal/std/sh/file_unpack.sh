# file_unpack: ARCHIVE DEST FORMAT STRIP. The archive is a copy: it is removed.
archive=$1 dest=$2 format=$3 strip=$4
trap 'rm -f -- "$archive" "$archive.tar"' EXIT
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
# apart from tar, so that a damaged archive is noticed before anything is written
# shellcheck disable=SC2086 # a tool and its options
$tool <"$archive" >"$archive.tar" || sr_fail "cannot decompress the archive"
set -- -xof "$archive.tar" -C "$dest"
if [ "$strip" -gt 0 ]; then
	set -- "$@" --strip-components "$strip"
fi
tar "$@" >&2 || sr_fail "cannot unpack the archive"
