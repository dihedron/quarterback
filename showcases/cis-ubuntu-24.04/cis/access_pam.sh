# The profiles of pam-auth-update given are on.

check() {
	cd /etc/pam.d
	grep -q 'pam_faillock.so preauth' common-auth
	grep -q 'pam_faillock.so authfail' common-auth
	grep -q pam_faillock.so common-account
	grep -q pam_pwquality.so common-password
	grep -q 'pam_pwhistory.so remember=24 enforce_for_root' common-password
	if grep -q nullok common-auth common-password; then exit 1; fi
}

apply() {
	DEBIAN_FRONTEND=noninteractive pam-auth-update --package --enable "$@"
}
