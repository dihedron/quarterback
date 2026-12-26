group("web", vars = {"env": "prod"})
host("web-01", address = "10.0.0.1", groups = ["web"])
host("web-02", address = "10.0.0.2", groups = ["web"])
host("db-01", vars = {"pw": secret("env:PW")})
