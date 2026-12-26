def main(ctx):
    print("hi")
    log.info("started", n = 1, tags = ["a"], pw = secret("env:X"), fn = len)
    log.warn("careful")
    log.debug("detail")
