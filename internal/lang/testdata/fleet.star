group("web", vars = {"env": "prod", "port": 80})
group("db", vars = {"env": "prod"})
for i in range(3):
    host("web-0%d" % i, address = "10.0.1.%d" % i, groups = ["web"])
host("db-01", address = "10.0.2.1", groups = ["db"], vars = {"role": "primary", "pw": secret("env:DB_PW")})
