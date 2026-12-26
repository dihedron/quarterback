printf 'raw \303\251'
sr_emit out args "$#|$1|$2|$3"
sr_emit out env "$V"
x=$(sr_emit out captured "è
two lines"; echo sub)
sr_emit out sub "$x"
sr_changed
sr_diff "- a
+ b"
sr_warn careful
if sr_have sh; then echo tail; fi
echo err >&2
read -r nothing || :
exit 7
