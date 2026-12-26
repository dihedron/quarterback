load("@op//pkg", "pkg")
load("@op//service", "service")

TOOLS = tools(provides = provides(packages = ["nginx"]))

def deploy(ctx, hosts):
    for h in hosts:
        if pkg.package(h, name = "nginx").changed:
            service.restart(h, name = "nginx")
