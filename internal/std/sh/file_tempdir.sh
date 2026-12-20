# file_tempdir: makes a private directory and says where.
sr_emit out path "$(sr_mktemp -d)"
