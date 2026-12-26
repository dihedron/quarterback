def main(ctx):
    s = secret("vault:kv/db#password")
    return [str(s), s.ref, type(s), bool(s), dir(s)]
