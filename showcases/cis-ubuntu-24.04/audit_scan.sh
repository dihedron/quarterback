# Scores the host, and prints a line for each rule: its result and its name.
# $1: directory of the reports; $2: the profile; $3: the content.

cd "$1"
# some checks are programs unpacked in /tmp, which a hardened host mounts noexec:
# a /tmp of its own, for this process only (the program of sh is the
# here-document: $1 is the profile, $2 the content)
unshare -m sh -s "$2" "$3" <<'EOF' 2>/dev/null |
mount -t tmpfs tmpfs /tmp && exec oscap xccdf eval --profile "xccdf_org.ssgproject.content_profile_cis_level$1_server" \
	--results results.xml --report report.html "$2"
EOF
	tr -d '\r' |
	awk '$1 == "Rule" { sub(/.*content_rule_/, "", $2); r = $2 } $1 == "Result" { print $2, r }'
