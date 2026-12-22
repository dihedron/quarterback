# The same host once sudo asks for a password: -f fleet-password.star
host("ubuntu", address = "10.247.0.10", user = "deploy", become = "sudo", become_password = secret("env:SUDO_PASSWORD"))
