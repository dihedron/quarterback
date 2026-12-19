FROM debian:12
RUN apt-get update && apt-get install -y --no-install-recommends openssh-server sudo && mkdir -p /run/sshd && ssh-keygen -A
RUN useradd -m -s /bin/bash deploy && echo 'deploy ALL=(ALL) NOPASSWD: ALL' >/etc/sudoers.d/deploy
RUN useradd -m -s /bin/sh asks && echo 'asks:pw-for-lab' | chpasswd && echo 'asks ALL=(ALL) ALL' >/etc/sudoers.d/asks
COPY --chmod=644 id.pub /etc/ssh/lab_keys
CMD ["/usr/sbin/sshd", "-D", "-e", "-o", "AuthorizedKeysFile=/etc/ssh/lab_keys"]
