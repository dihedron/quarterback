def main(ctx):
    pw = secret("env:PW")
    r = demo.echo(ctx.fleet.host("a"), path = "/p", token = pw, auth = struct(user = "u", key = pw), keys = {"k": pw}, tags = ["x", "y"], wait = "90s")
    demo.say(secret = demo.keypair().out.private)
    e = attempt(demo.fails, secret = pw).error
    return [r.out.text, e.kind, e.op, e.message, demo.say(secret = pw).out.text]
