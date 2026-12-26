def main(ctx):
    up = wait_for(host("up"))
    down = attempt(wait_for, host("down"), timeout = "10ms")
    key = attempt(wait_for, host("key"))
    wait_for(host("down"), condition = "port", port = 80)
    wait_for(host("down"), condition = "regex", path = "/log", regex = "^ready$")
    return [up, down.ok, down.error.kind, down.error.host, down.error.message, key.error.kind]
