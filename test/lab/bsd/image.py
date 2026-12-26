#!/usr/bin/env python3
"""Makes the disk image of one BSD for the lab, from the official one.

    image.py SYSTEM DIR KEY.pub

Leaves DIR/SYSTEM.qcow2, and its SSH host keys in DIR/SYSTEM.keys. Each system
is started in QEMU, driven over its serial console until it takes the lab's SSH
key, and then prepared by files/prepare.sh over SSH.
"""

import hashlib
import http.server
import lzma
import gzip
import os
import re
import shutil
import socket
import subprocess
import sys
import threading
import time
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))

# the official images; the sums are those the projects publish
IMAGES = {
    "freebsd": (
        "https://download.freebsd.org/releases/VM-IMAGES/15.2-RELEASE/amd64/Latest/FreeBSD-15.2-RELEASE-amd64-BASIC-CLOUDINIT-ufs.qcow2.xz",
        "sha256", "e07479cac65f61f44623b3251aeae53223887e0fc2347d84ed190f01e9d1425b"),
    "openbsd": (
        "https://cdn.openbsd.org/pub/OpenBSD/8.0/amd64/install80.iso",
        "sha256", "bc85d747c6ee4354d14fbfeee38087500386a2e9d86fa7b5ab13d840d902aa33"),
    "netbsd": (
        "https://cdn.netbsd.org/pub/NetBSD/images/11.1/NetBSD-11.1-amd64-live.img.gz",
        "sha512", "7a65863f0d14cfcc5cc7d1e18f56a4b997d2a813cecdce5c766c169d906e4a692857b7922d5a7c222ca3977de44e56186893157225270bd15587bb640de70ee9"),
}
DISK = "8G"


def fetch(system, dest):
    url, kind, want = IMAGES[system]
    path = os.path.join(dest, url.rsplit("/", 1)[1])
    if not os.path.exists(path):
        with urllib.request.urlopen(url) as r, open(path + ".part", "wb") as f:
            shutil.copyfileobj(r, f)
        os.rename(path + ".part", path)
    with open(path, "rb") as f:
        have = hashlib.file_digest(f, kind).hexdigest()
    if have != want:
        sys.exit(f"{path}: the {kind} is {have}, not {want}")
    return path


def unpack(opener, src, dest):
    with opener(src) as r, open(dest, "wb") as f:
        shutil.copyfileobj(r, f, 1 << 20)


class Console:
    """The serial console of a machine."""

    def __init__(self, path, log):
        self.s = socket.socket(socket.AF_UNIX)
        for _ in range(200):
            try:
                self.s.connect(path)
                break
            except OSError:
                time.sleep(0.05)
        else:
            sys.exit("QEMU did not start")
        self.log, self.seen = log, ""

    def expect(self, pattern, timeout):
        """Waits for pattern, and forgets what came before its end."""
        end = time.monotonic() + timeout
        while not (m := re.search(pattern, self.seen)):
            self.s.settimeout(max(0.1, end - time.monotonic()))
            try:
                data = self.s.recv(65536)
            except TimeoutError:
                data = b""
            if not data:
                sys.exit(f"no {pattern!r} on the console: see {self.log.name}")
            self.log.write(data)
            self.log.flush()
            self.seen += data.decode("utf-8", "replace")
        self.seen = self.seen[m.end():]
        return m.group(0)

    def send(self, line):
        self.s.sendall(line.encode() + b"\r")


def freebsd(c, key):
    c.expect("login:", 240)  # cloud-init's data did the rest


def openbsd(c, key):
    c.expect("boot>", 60)
    c.send("set tty com0")
    c.expect("boot>", 20)
    c.send("boot")
    c.expect(r"\(A\)utoinstall or \(S\)hell\?", 120)
    c.send("a")
    c.expect(r"esponse file location\?.*\]", 60)
    c.send(f"http://10.0.2.2:{serve(key)}/install.conf")
    c.expect("CONGRATULATIONS", 600)
    c.expect("login:", 240)


def netbsd(c, key):
    # the first start grows the disk and starts again
    while c.expect(r"Choose an option|login:", 240) != "login:":
        c.s.sendall(b"3")  # with no return, which would take the default
        c.expect("> ", 20)
        c.send("consdev com0")
        c.expect("> ", 20)
        c.send("boot")
    c.send("root")
    c.expect("# ", 60)
    for line in (
        "echo consdev=com0 >>/boot.cfg",  # as LXD's console is
        f"mkdir -p -m 700 /root/.ssh; echo '{key}' >/root/.ssh/authorized_keys",
        "echo 'PermitRootLogin prohibit-password' >>/etc/ssh/sshd_config",
        "/etc/rc.d/sshd restart",
    ):
        c.send(line)
        c.expect("# ", 60)


def serve(key):
    """Serves install.conf to the installer, on a port of this host only."""
    text = open(os.path.join(HERE, "files/install.conf")).read().replace("@KEY@", key).encode()

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.send_header("Content-Length", str(len(text)))
            self.end_headers()
            self.wfile.write(text)

        def log_message(self, *args):
            pass

    server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server.server_port


def main(system, dest, keyfile):
    key = open(keyfile).read().strip()
    source = fetch(system, dest)
    base = os.path.join(dest, system)
    disk, sock = base + ".work", base + ".sock"
    if os.path.exists(sock):
        os.remove(sock)
    form, more = "qcow2", []
    if system == "freebsd":
        unpack(lzma.open, source, disk)
        seed = base + ".seed"
        os.makedirs(seed, exist_ok=True)
        user_data = open(os.path.join(HERE, "files/user-data")).read().replace("@KEY@", key)
        open(seed + "/user-data", "w").write(user_data)
        open(seed + "/meta-data", "w").write("instance-id: lab\nlocal-hostname: freebsd\n")
        subprocess.run(["genisoimage", "-quiet", "-o", base + ".iso", "-V", "cidata", "-J", "-r", seed + "/user-data", seed + "/meta-data"], check=True)
        more = ["-cdrom", base + ".iso"]
    elif system == "openbsd":
        subprocess.run(["qemu-img", "create", "-q", "-f", form, disk, DISK], check=True)
        more = ["-cdrom", source, "-boot", "order=cd,once=d"]
    else:
        form = "raw"
        unpack(gzip.open, source, disk)
    if system != "openbsd":
        subprocess.run(["qemu-img", "resize", "-q", "-f", form, disk, DISK], check=True)

    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = str(s.getsockname()[1])
    # as LXD's machines: q35, the disk on virtio-scsi
    vm = subprocess.Popen(
        ["qemu-system-x86_64", "-machine", "q35", "-enable-kvm", "-cpu", "host", "-m", "2048", "-smp", "2", "-nographic", "-monitor", "none",
         "-serial", f"unix:{sock},server=on,wait=off", "-netdev", f"user,id=n0,hostfwd=tcp:127.0.0.1:{port}-:22", "-device", "virtio-net-pci,netdev=n0",
         "-device", "virtio-scsi-pci", "-drive", f"file={disk},format={form},if=none,id=d0", "-device", "scsi-hd,drive=d0", *more],
        stdin=subprocess.DEVNULL)
    try:
        with open(base + ".log", "wb") as log:
            c = Console(sock, log)
            globals()[system](c, key)
            threading.Thread(target=drain, args=(c,), daemon=True).start()
            hosts = base + ".known"
            if os.path.exists(hosts):
                os.remove(hosts)
            ssh = ["ssh", "-p", port, "-i", keyfile.removesuffix(".pub"), "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=accept-new",
                   "-o", "UserKnownHostsFile=" + hosts, "-o", "ConnectTimeout=10", "-o", "ConnectionAttempts=12", "root@127.0.0.1"]
            script = open(os.path.join(HERE, "files/prepare.sh")).read().replace("@KEY@", key)
            subprocess.run([*ssh, "sh -s"], input=script.encode(), check=True, timeout=600)
            keys = subprocess.run([*ssh, "cat /etc/ssh/ssh_host_ed25519_key.pub"], check=True, capture_output=True, text=True, timeout=60).stdout
            subprocess.run([*ssh, "PATH=/sbin:/usr/sbin:/bin:/usr/bin shutdown -p now"], stdin=subprocess.DEVNULL, capture_output=True, timeout=60)
            vm.wait(120)
    finally:
        if vm.poll() is None:
            vm.kill()
            vm.wait()
    subprocess.run(["qemu-img", "convert", "-f", form, "-O", "qcow2", disk, base + ".tmp"], check=True)
    os.remove(disk)
    with open(base + ".keys", "w") as f:
        f.write(" ".join(keys.split()[:2]) + "\n")
    os.rename(base + ".tmp", base + ".qcow2")  # last: it says that all is done


def drain(c):
    """Keeps reading the console, or the machine would block on it."""
    c.s.settimeout(None)
    while data := c.s.recv(65536):
        c.log.write(data)


if __name__ == "__main__":
    if len(sys.argv) != 4 or sys.argv[1] not in IMAGES:
        sys.exit(__doc__)
    main(*sys.argv[1:])
