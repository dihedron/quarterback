load("@op//cmd", "cmd")

REQUIRES = requires(sidera = "[0.13.0,)")

TOOLS = tools(required = ["uname"])
def main(ctx):
    hosts = ctx.fleet.all()
    for h in hosts:
        wait_for(h, timeout = "30s")
    return parallel(hosts, lambda h: cmd.run(h, argv = ["uname", "-s"]).out.stdout).values()
