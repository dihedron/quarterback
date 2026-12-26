load("@op//cmd", "cmd")

def main(ctx):
    for h in ctx.fleet.select("host:*"):
        cmd.sh(h, scirpt = "true")
        cmd.shh(h, script = "true")
        f = spawn(cmd.sh, h, script = "true")
