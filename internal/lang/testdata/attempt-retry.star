def main(ctx):
    calls = {"n": 0}
    def flaky():
        calls["n"] += 1
        if calls["n"] < 3:
            fail("try %d" % calls["n"])
        return calls["n"]
    ok = attempt(lambda x, y = 1: x + y, 1, y = 2)
    bad = attempt(fail, "boom")
    return [ok.ok, ok.value, ok.error, bad.ok, bad.value, bad.error.kind, bad.error.message, retry(flaky, attempts = 3, delay = "2s", backoff = 2.0)]
