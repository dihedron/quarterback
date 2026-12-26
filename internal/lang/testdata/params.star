PARAMS = params(
    env = param.string(enum = ["staging", "prod"], default = "staging", doc = "where"),
    count = param.int(default = 2),
    ratio = param.float(default = 1),
    dry = param.bool(default = False),
    tags = param.list(of = "string", default = []),
    wait = param.duration(default = "90s"),
    dest = param.path(default = "/opt//app/"),
    token = param.secret(default = "env:TOKEN"),
    name = param.string(),
)

def main(ctx):
    p = ctx.params
    return [p.env, p.count, p.ratio, p.dry, p.tags, p.wait, p.dest, p.token.ref, p.name]
