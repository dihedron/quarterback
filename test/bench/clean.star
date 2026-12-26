"""Removes what the benchmark leaves."""

load("@op//file", "file")

REQUIRES = requires(sidera = "[0.13.0,)")
def main(ctx):
    parallel(ctx.fleet.all(), lambda h: file.absent(h, path = "/opt/bench", recurse = True, _become = True))
