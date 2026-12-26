load("@op//cmd", "cmd")
load("@op//pkg", "pkg")
load("//lib.star", "deploy")

TOOLS = tools(required = ["jq"])

def main(ctx):
    h = ctx.fleet.host("web-00")
    return deploy(h, ctx.params.what)
