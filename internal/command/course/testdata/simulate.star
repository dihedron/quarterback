load("@op//local", "local")
def main(ctx):
    w = local.write(dest = ".state/x", content = "x\n")
    return w.changed
