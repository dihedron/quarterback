def main(ctx):
    new = host("web-09", address = "10.0.1.9", user = "debian", groups = ["web"], vars = {"k": secret("env:K")})
    web = ctx.fleet.group("web") | hostset([new])
    return [new.runtime, new.port, web.names(), len(hostset()), new.vars["k"].ref]
