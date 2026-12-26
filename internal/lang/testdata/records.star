Endpoint = record("Endpoint", host = "string", port = "int", tls = "optional[bool]")
Server = record("Server", ep = Endpoint, tags = "list[string]", weights = "map[string,float]", mode = "enum{a,b}", timeout = "duration", root = "path", key = "secret", raw = "bytes")

def main(ctx):
    ep = Endpoint(host = "db", port = 5432)
    s = Server(ep = ep, tags = ("x",), weights = {"a": 1}, mode = "a", timeout = "1h", root = "/a/../b", key = secret("env:K"), raw = b"x")
    return [ep.tls, str(ep), s.weights, s.timeout, s.root, s.tags, ep == Endpoint(host = "db", port = 5432), ep != Endpoint(host = "db", port = 1), type(ep), dir(ep), Endpoint, Endpoint.name if hasattr(Endpoint, "name") else "-"]
