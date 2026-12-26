def f(n):
    return g(n)

def g(n):
    return f(n)

def main(ctx):
    return f(3)
