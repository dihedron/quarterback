# Scores the host, and prints a line for each rule: its result and its name.
# $1: directory of the reports; $2: the profile; $3: the content.

cd "$1"
# some checks are programs unpacked in /tmp, which a hardened host mounts noexec:
# a /tmp of its own, for this process only
unshare -m sh -c 'mount -t tmpfs tmpfs /tmp && exec "$@"' - \
	oscap xccdf eval --profile "xccdf_org.ssgproject.content_profile_cis_level$2_server" \
	--results results.xml --report report.html "$3" 2>/dev/null |
	tr -d '\r' |
	awk '$1 == "Rule" { sub(/.*content_rule_/, "", $2); r = $2 } $1 == "Result" { print $2, r }'
