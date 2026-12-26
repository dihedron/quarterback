load("@op//cmd", "cmd")

REQUIRES = requires(sidera = "[0.13.0,)")

TOOLS = tools(required = ["sha256sum"])
def hash(h):
    return [cmd.sh(h, script = 'printf %s "$V" | sha256sum', secret_env = {"V": secret("toy:a")}).out.stdout.split(" ")[0] for _ in range(2)]
def main(ctx):
    return parallel(ctx.fleet.all(), hash).values()
