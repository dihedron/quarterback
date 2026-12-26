load("@op//cmd", "cmd")

REQUIRES = requires(sidera = "[0.13.0,)")

def main(ctx):
    cmd.sh(ctx.fleet.host("debian"), script = "exit 3", secret_env = {"V": secret("toy:b")})
