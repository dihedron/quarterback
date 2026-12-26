group("web", vars = {"env": "prod", "port": 80})
host("web-01", address = "10.0.0.1", user = "sr", become = "sudo", groups = ["web"], vars = {"port": 8080})
host("db-01", port = 2222, vars = {"pw": secret("env:PW")}, host_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIE5i3JjDUaFwYb/wsfX2e/7oPtvcZMzxoQ+NyO4Y53UT")
