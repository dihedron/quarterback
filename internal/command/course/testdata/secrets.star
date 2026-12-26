PARAMS = params(api_token = param.string(), env = param.string())
def main(ctx):
    return ctx.params.env
