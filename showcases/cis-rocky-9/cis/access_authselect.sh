# A profile of this host's own, as CIS asks, with the features given: a copy of
# the one in use, with its features, or of the smallest, which knows local
# accounts only.

check() {
	authselect check
	now=$(authselect current --raw)
	case $now in custom/*) ;; *) exit 1 ;; esac
	for feature; do case " $now " in *" $feature "*) ;; *) exit 1 ;; esac; done
}

apply() {
	now=$(authselect current --raw 2>/dev/null) || now=minimal
	case $now in
	custom/*) ;;
	*)
		rm -rf /etc/authselect/custom/cis
		authselect create-profile cis --base-on "${now%% *}"
		features=${now#"${now%% *}"}
		# shellcheck disable=SC2086 # a list of words
		authselect select custom/cis $features --force
		;;
	esac
	for feature; do authselect enable-feature "$feature"; done
	authselect apply-changes
}
