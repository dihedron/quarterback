load("@op//t", "t")
load("//lib/b.star", _who = "who")

who = _who

def deploy(h, src):
    t.cp(h, src = src, dest = "/etc/x")

def escape(h):
    t.cp(h, src = "../../x", dest = "/etc/x")
