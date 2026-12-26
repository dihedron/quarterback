load("@op//pkg", "pkg")
load("@op//service", "service")

TOOLS = tools(provides = provides(packages = ["nginx"]))

def deploy(ctx, hosts):
    for h in hosts:
        attempt(pkg.package, h, name = "nginx")
        service.restart(h, name = "nginx")
