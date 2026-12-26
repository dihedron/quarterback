load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//local", "local")

def main(ctx):
    local.read(src = "missing.yaml")
    for h in ctx.fleet.select("host:*"):
        cmd.sh(h, src = "there.sh")
        cmd.ensure(h, src = "lost.sh")
        file.copy(h, src = "gone", dest = "/tmp/x")
        cmd.sh(h, src = "OUTSIDE")
        cmd.sh(h, src = h.name + ".sh")
