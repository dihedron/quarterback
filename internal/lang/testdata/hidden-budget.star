def spin():
    for i in range(10 * 1000 * 1000 * 1000):
        pass

def main(ctx):
    o = attempt(spin)
    return retry(spin, attempts = 2)
