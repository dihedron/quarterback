FROM alpine:3
RUN apk add --no-cache openrc
RUN printf '#!/sbin/openrc-run\ncommand=/bin/sleep\ncommand_args=infinity\ncommand_background=true\npidfile=/run/lab.pid\nextra_started_commands=reload\nreload() { true; }\n' >/etc/init.d/lab && chmod 755 /etc/init.d/lab
# not "sleep infinity": process 1 must reap what the service leaves
CMD ["sh", "-c", "mkdir -p /run/openrc && touch /run/openrc/softlevel && while :; do sleep 1; done"]
