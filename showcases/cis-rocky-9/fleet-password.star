# The same host once sudo asks for a password: -f fleet-password.star
host("rocky", address = "10.247.0.16", user = "deploy", become = "sudo", become_password = secret("env:SUDO_PASSWORD"))
