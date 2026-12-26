REQUIRES = requires(sidera = "[0.1.0,)", plugins = {"say": "[0.1.0,0.2.0)"})

load("@op//say", "say")
load("@op//cmd", "cmd")

PARAMS = params(text = param.string(default = "hello"))

def main(ctx):
    r = say.say(text = ctx.params.text, token = secret("env:SR_TEST_TOKEN"))
    return {"hosts": [h.name for h in ctx.fleet.all()], "text": r.out.text}

def word(ctx):
    return say.say(text = "w", token = secret("say:w")).out.text

def reach(ctx):
    cmd.run(ctx.fleet.host("listed"), argv = ["true"])
