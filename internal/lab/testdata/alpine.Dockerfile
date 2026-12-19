FROM alpine:3
RUN apk add --no-cache openssh-server doas && ssh-keygen -A
RUN adduser -D deploy && passwd -u deploy && echo 'permit nopass deploy' >/etc/doas.conf
COPY --chmod=644 id.pub /etc/ssh/lab_keys
CMD ["/usr/sbin/sshd", "-D", "-e", "-o", "AuthorizedKeysFile=/etc/ssh/lab_keys", "-o", "AllowTcpForwarding=yes"]
